package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Proxy is an HTTP proxy for localhost. HTTPS traffic arrives as CONNECT; the
// first client bytes (TLS ClientHello) are transformed before being forwarded.
type Proxy struct {
	ln         net.Listener
	srv        *http.Server
	strategy   Strategy
	resolver   *Resolver
	transport  *http.Transport
	httpMods   map[string]bool
	useLearned bool
	fakeOpts   fakeOptions
	verbose    bool
}

func NewProxy(addr string, st Strategy, resolver *Resolver) (*Proxy, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	p := &Proxy{ln: ln, strategy: st, resolver: resolver, useLearned: true}
	p.transport = &http.Transport{
		Proxy:                 nil,
		DialContext:           resolver.DialContext,
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	p.srv = &http.Server{
		Handler:           http.HandlerFunc(p.handle),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return p, nil
}

func (p *Proxy) Addr() string                       { return p.ln.Addr().String() }
func (p *Proxy) Serve() error                       { return p.srv.Serve(p.ln) }
func (p *Proxy) Shutdown(ctx context.Context) error { return p.srv.Shutdown(ctx) }
func (p *Proxy) Close() error                       { return p.srv.Close() }

func (p *Proxy) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.handlePlainHTTP(w, r)
}

func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	target := r.Host
	if _, _, err := net.SplitHostPort(target); err != nil {
		target = net.JoinHostPort(target, "443")
	}

	dbg("CONNECT %s", target)
	up, err := p.resolver.DialContext(r.Context(), "tcp", target)
	dbg("dial %s err=%v", target, err)
	if err != nil {
		http.Error(w, "cannot connect to "+target+": "+err.Error(), http.StatusBadGateway)
		return
	}
	if tc, ok := up.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "connection hijacking unsupported", http.StatusInternalServerError)
		return
	}
	client, rw, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		client.Close()
		up.Close()
		return
	}
	_ = rw.Flush()

	forwardFirstPayload(client, up, target, p.strategy, p.useLearned, p.fakeOpts)
}

// forwardFirstPayload reads the first client payload (normally a TLS
// ClientHello), applies the desync strategy, then relays the connection. It is
// shared by the HTTP CONNECT and SOCKS5 front-ends.
func forwardFirstPayload(client, up net.Conn, target string, st Strategy, useLearned bool, fakeOpts fakeOptions) {
	if useLearned {
		st = st.ForHost(target)
	}
	first := readFirstPayload(client)
	dbg("target=%s upstream=%s first=%d tlsComplete=%v", target, up.RemoteAddr(), len(first), tlsRecordComplete(first))
	if len(first) > 0 && st.Fake {
		if err := injectFake(up, first, fakeOpts); err != nil {
			dbg("fake injection skipped: %v", err)
		}
	}
	if len(first) > 0 {
		chunks, delay := st.Chunks(first)
		dbg("strategy=%s chunks=%d", st.Raw, len(chunks))
		if len(chunks) == 0 {
			if _, err := up.Write(first); err != nil {
				client.Close()
				up.Close()
				return
			}
		} else if err := writeChunks(up, chunks, delay); err != nil {
			dbg("strategy %s write failed: %v", st.Raw, err)
			client.Close()
			up.Close()
			return
		}
	}

	relay(client, up)
}

// writeChunks writes the strategy output in send order, honouring dropped
// (TTL=1) chunks, urgent filler bytes and the inter-segment delay.
func writeChunks(c net.Conn, chunks []Chunk, delay time.Duration) error {
	baseTTL, err := connTTL(c)
	if err != nil || baseTTL <= 0 {
		baseTTL = 64
	}
	for i, ch := range chunks {
		if ch.OOB {
			// One urgent byte, dropped from the stream by the peer's TCP
			// stack. Never written as normal data.
			_ = sendUrgentByte(c, 'a')
		}
		dropped := false
		if ch.Drop {
			if err := setConnTTL(c, 1); err != nil {
				dbg("TTL=1 failed, falling back to plain reorder: %v", err)
			} else {
				dropped = true
			}
		}
		if len(ch.Data) > 0 {
			if _, err := c.Write(ch.Data); err != nil {
				if dropped {
					_ = setConnTTL(c, baseTTL)
				}
				return err
			}
		}
		if dropped {
			_ = setConnTTL(c, baseTTL)
		}
		if i < len(chunks)-1 && delay > 0 {
			time.Sleep(delay)
		}
	}
	return nil
}

func withRawConn(c net.Conn, fn func(fd uintptr) error) error {
	tcp, ok := c.(*net.TCPConn)
	if !ok {
		return errors.New("not a TCP connection")
	}
	sc, err := tcp.SyscallConn()
	if err != nil {
		return err
	}
	var inner error
	if err := sc.Control(func(fd uintptr) { inner = fn(fd) }); err != nil {
		return err
	}
	return inner
}

func (p *Proxy) handlePlainHTTP(w http.ResponseWriter, r *http.Request) {
	if !r.URL.IsAbs() {
		http.Error(w, "this is a proxy; use absolute-form requests", http.StatusBadRequest)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Connection")
	out.Header.Del("Proxy-Authorization")
	out.Header.Del("Connection")
	out.Close = false

	if p.httpMod("dcsmix") && out.Host != "" {
		out.Host = mixCase(out.Host)
	}

	resp, err := p.transport.RoundTrip(out)
	if err != nil {
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// readFirstPayload reads the beginning of the client stream. For TLS it waits
// until the SNI can be located, following a ClientHello that spans several
// records (modern post-quantum hellos do), then returns the buffer whole so the
// strategy can split it precisely.
func readFirstPayload(client net.Conn) []byte {
	buf := make([]byte, 0, 65536)
	tmp := make([]byte, 32768)
	deadline := 2 * time.Second

	for len(buf) < 65536 {
		_ = client.SetReadDeadline(time.Now().Add(deadline))
		n, err := client.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if !looksTLS(buf) {
				break
			}
			if helloReady(buf) {
				break
			}
			deadline = 400 * time.Millisecond
		}
		if err != nil {
			break
		}
	}
	_ = client.SetReadDeadline(time.Time{})
	return buf
}

func relay(client, upstream net.Conn) {
	var once sync.Once
	closeBoth := func() {
		once.Do(func() {
			client.Close()
			upstream.Close()
		})
	}
	done := make(chan struct{}, 2)
	go func() {
		n, err := io.Copy(upstream, client)
		dbg("c->s copied=%d err=%v", n, err)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		n, err := io.Copy(client, upstream)
		dbg("s->c copied=%d err=%v", n, err)
		closeWrite(client)
		done <- struct{}{}
	}()
	<-done
	<-done
	closeBoth()
}

func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
		return
	}
	_ = c.Close()
}

func dbg(format string, args ...any) {
	if os.Getenv("Z2DEBUG") != "" {
		log.Printf(format, args...)
	}
}

func (p *Proxy) httpMod(name string) bool {
	return p.httpMods != nil && p.httpMods[name]
}

// mixCase alternates letter case in a hostname (the dcsmix HTTP tweak).
// DNS names are case-insensitive, but filters that match the Host value
// literally are thrown off.
func mixCase(s string) string {
	b := []byte(s)
	upper := false
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z':
			if upper {
				b[i] = c - 'a' + 'A'
			}
			upper = !upper
		case c >= 'A' && c <= 'Z':
			if !upper {
				b[i] = c - 'A' + 'a'
			}
			upper = !upper
		}
	}
	return string(b)
}

// parseProxyURL is used by tests.
func parseProxyURL(s string) (*url.URL, error) {
	if strings.Contains(s, "://") {
		return url.Parse(s)
	}
	if _, port, err := net.SplitHostPort(s); err == nil {
		if _, convErr := strconv.Atoi(port); convErr == nil {
			return url.Parse("http://" + s)
		}
	}
	return nil, errors.New("invalid proxy address: " + s)
}
