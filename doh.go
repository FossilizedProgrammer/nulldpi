package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/dns/dnsmessage"
)

// Resolver resolves hostnames over DNS-over-HTTPS so that poisoned system DNS
// cannot redirect blocked domains to a censorship address. It falls back to
// the system resolver only if every DoH endpoint fails.
type Resolver struct {
	endpoints []string
	client    *http.Client
	timeout   time.Duration
	pins      map[string]string

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	ips    []string
	expiry time.Time
}

// desyncFirstWriteConn applies a desync strategy to the first payload written
// on a connection whose ClientHello is sent by the engine itself (its own DoH
// request). A relayed connection gets the same treatment in
// forwardFirstPayload; without it the encrypted-DNS handshake leaves in one
// readable segment and a DPI that MITMs DoH can intercept it.
type desyncFirstWriteConn struct {
	net.Conn
	st Strategy

	mu    sync.Mutex
	buf   []byte
	done  bool
	armed bool
}

// firstWriteGrace is how long the first payload is collected before it is
// desynced. Go's TLS stack writes a ClientHello in more than one Write, so a
// single Write is not the whole hello; the SNI cannot be located until the
// last piece has arrived.
const firstWriteGrace = 20 * time.Millisecond

func (c *desyncFirstWriteConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return c.Conn.Write(p)
	}
	c.buf = append(c.buf, p...)
	if !c.armed {
		c.armed = true
		go func() {
			time.Sleep(firstWriteGrace)
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.done {
				c.flush()
			}
		}()
	}
	c.mu.Unlock()
	return len(p), nil
}

func (c *desyncFirstWriteConn) flush() {
	c.done = true
	if len(c.buf) == 0 {
		return
	}
	chunks, delay := c.st.Chunks(c.buf)
	info, perr := parseHello(c.buf)
	sni, snilen, hsok := 0, 0, false
	if info != nil {
		sni, snilen, hsok = info.sniHs, info.sniLen, info.hsComplete
	}
	dbg("doh first payload=%d tls=%v chunks=%d step=%d raw=%q parseerr=%v sni=%d snilen=%d hscomplete=%v lens=%v", len(c.buf), looksTLS(c.buf), len(chunks), len(c.st.Steps), c.st.Raw, perr, sni, snilen, hsok, chunkLens(chunks))
	if len(chunks) == 0 {
		_, _ = c.Conn.Write(c.buf)
		return
	}
	// Write on the raw TCP conn: the oob strategies need *net.TCPConn to send
	// the urgent byte.
	if err := writeChunks(c.Conn, chunks, delay); err != nil {
		dbg("doh strategy %s write failed: %v", c.st.Raw, err)
	}
}

// helloPreset lets a test pick the browser whose ClientHello is imitated;
// Chrome is the default.
func helloPreset() utls.ClientHelloID {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("NULLDPI_TLS_HELLO"))) {
	case "firefox":
		return utls.HelloFirefox_Auto
	case "safari":
		return utls.HelloSafari_Auto
	case "ios":
		return utls.HelloIOS_Auto
	case "edge":
		return utls.HelloEdge_Auto
	case "random":
		return utls.HelloRandomizedALPN
	}
	return utls.HelloChrome_Auto
}

// chunkLens is the size of each chunk the strategy would send, for debugging.
func chunkLens(chunks []Chunk) []int {
	out := make([]int, 0, len(chunks))
	for _, ch := range chunks {
		if ch.OOB {
			out = append(out, -1)
			continue
		}
		out = append(out, len(ch.Data))
	}
	return out
}

// newBrowserConn wraps conn in a TLS client whose ClientHello is Chrome's, with
// HTTP/1.1 as the only advertised ALPN (the request on top is HTTP/1.1).
func newBrowserConn(conn net.Conn, host string) (*utls.UConn, error) {
	id := helloPreset()
	spec, err := utls.UTLSIdToSpec(id)
	if err != nil {
		return nil, err
	}
	for i, ext := range spec.Extensions {
		if _, ok := ext.(*utls.ALPNExtension); ok {
			spec.Extensions[i] = &utls.ALPNExtension{AlpnProtocols: []string{"http/1.1"}}
		}
	}
	uc := utls.UClient(conn, &utls.Config{ServerName: host}, utls.HelloCustom)
	if err := uc.ApplyPreset(&spec); err != nil {
		return nil, err
	}
	return uc, nil
}

// NewResolver builds a DoH resolver. Endpoints may pin an address for a name
// written as https://name/dns-query#IP[:port]: the request keeps the name (so
// the certificate and SNI are the name's) but dials the pinned address, which
// is how a name-routed endpoint is reached on a network that blocks or forges
// the names of DNS servers. dohStrategy is applied to each DoH connection's
// first payload, so the encrypted-DNS handshake is hidden from a DPI exactly
// like a relayed site.
func NewResolver(endpoints []string, timeout time.Duration, dohStrategy Strategy) *Resolver {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	pins := make(map[string]string)
	for _, ep := range endpoints {
		u, err := url.Parse(ep)
		if err != nil || u.Fragment == "" {
			continue
		}
		pin := strings.TrimSpace(u.Fragment)
		if net.ParseIP(strings.Trim(pin, "[]")) == nil {
			if h, _, err := net.SplitHostPort(pin); err != nil || net.ParseIP(h) == nil {
				continue
			}
		}
		pins[u.Hostname()] = pin
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	tr := &http.Transport{
		Proxy: nil, // never route DoH through a broken system proxy
		// The handshake is done here, with a browser's ClientHello: a filter
		// that MITMs encrypted DNS fingerprints the TLS client, and Go's own
		// hello is on that list while a browser's is let through.
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// Endpoints are IP literals or pinned; force IPv4 to avoid broken IPv6.
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			target := net.JoinHostPort(host, port)
			if pin, ok := pins[host]; ok {
				if _, _, err := net.SplitHostPort(pin); err != nil {
					pin = net.JoinHostPort(pin, port)
				}
				target = pin
			}
			c, err := dialer.DialContext(ctx, "tcp4", target)
			if err != nil {
				return nil, err
			}
			thin := &desyncFirstWriteConn{Conn: c, st: dohStrategy}
			uc, err := newBrowserConn(thin, host)
			if err != nil {
				_ = c.Close()
				return nil, err
			}
			if err := uc.HandshakeContext(ctx); err != nil {
				_ = c.Close()
				dbg("doh tls %s handshake failed: %v", host, err)
				return nil, err
			}
			st := uc.ConnectionState()
			dbg("doh tls %s ok alpn=%q ver=%x", host, st.NegotiatedProtocol, st.Version)
			return uc, nil
		},
		ForceAttemptHTTP2:     false,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
	}
	return &Resolver{
		endpoints: endpoints,
		client:    &http.Client{Transport: tr, Timeout: timeout},
		timeout:   timeout,
		pins:      pins,
		cache:     make(map[string]cacheEntry),
	}
}

// LookupHost returns IPv4 addresses first, then IPv6 addresses.
func (r *Resolver) LookupHost(ctx context.Context, host string) ([]string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}, nil
	}
	if strings.EqualFold(host, "localhost") {
		return []string{"127.0.0.1"}, nil
	}

	r.mu.Lock()
	if e, ok := r.cache[host]; ok && time.Now().Before(e.expiry) {
		ips := append([]string(nil), e.ips...)
		r.mu.Unlock()
		return ips, nil
	}
	r.mu.Unlock()

	var ips []string
	var lastErr error
	for _, qtype := range []int{1, 28} {
		got, err := r.query(ctx, host, qtype)
		if err != nil {
			lastErr = err
			continue
		}
		for _, ip := range got {
			if !containsStr(ips, ip) {
				ips = append(ips, ip)
			}
		}
		if len(ips) > 0 && qtype == 1 {
			break // A records are enough; skip AAAA
		}
	}

	if len(ips) == 0 {
		// Last resort: system resolver (may be poisoned).
		addrs, err := net.DefaultResolver.LookupHost(ctx, host)
		if err != nil {
			if lastErr == nil {
				lastErr = err
			}
			return nil, fmt.Errorf("DoH lookup failed for %s: %w", host, lastErr)
		}
		for _, addr := range addrs {
			if ip := net.ParseIP(addr); ip != nil && !isPoisonAnswer(ip) {
				ips = append(ips, addr)
			}
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("DNS for %s returned only sinkhole addresses; refusing to connect", host)
		}
	}

	// Prefer IPv4.
	sortIPv4First(ips)
	r.mu.Lock()
	r.cache[host] = cacheEntry{ips: append([]string(nil), ips...), expiry: time.Now().Add(5 * time.Minute)}
	r.mu.Unlock()
	return ips, nil
}

func (r *Resolver) query(ctx context.Context, host string, qtype int) ([]string, error) {
	var lastErr error
	qctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	qtypeName := "A"
	if qtype == 28 {
		qtypeName = "AAAA"
	}

	for _, base := range r.endpoints {
		u, err := url.Parse(base)
		if err != nil {
			lastErr = err
			continue
		}
		u.Fragment = ""

		// Ask over RFC 8484 wireformat first: it is what every DoH server
		// speaks, while the JSON API is optional (OpenDNS answers it with
		// HTTP 400). Fall back to JSON for the few servers that only know it.
		out, werr := r.wireQuery(qctx, u, host, qtype)
		if len(out) > 0 {
			return out, nil
		}
		out, jerr := r.jsonQuery(qctx, u, host, qtype, qtypeName)
		if len(out) > 0 {
			return out, nil
		}
		switch {
		case werr != nil:
			lastErr = werr
		case jerr != nil:
			lastErr = jerr
		default:
			lastErr = fmt.Errorf("%s: no usable %s records for %s (all answers looked poisoned)", base, qtypeName, host)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no DoH endpoints configured")
	}
	return nil, lastErr
}

// wireQuery performs an RFC 8484 DoH lookup (application/dns-message).
func (r *Resolver) wireQuery(ctx context.Context, u *url.URL, host string, qtype int) ([]string, error) {
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		return nil, err
	}
	msg := dnsmessage.Message{
		Header:    dnsmessage.Header{RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.Type(qtype), Class: dnsmessage.ClassINET}},
	}
	packed, err := msg.Pack()
	if err != nil {
		return nil, err
	}
	tp := *u
	tp.RawQuery = ""
	tp.Fragment = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tp.String(), bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	req.Header.Set("User-Agent", appName+"/"+version)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d for wireformat", u.Host, resp.StatusCode)
	}
	var reply dnsmessage.Message
	if err := reply.Unpack(body); err != nil {
		return nil, fmt.Errorf("%s: invalid DNS reply: %w", u.Host, err)
	}
	var out []string
	for _, a := range reply.Answers {
		var ip net.IP
		switch b := a.Body.(type) {
		case *dnsmessage.AResource:
			ip = net.IP(b.A[:])
		case *dnsmessage.AAAAResource:
			ip = net.IP(b.AAAA[:])
		default:
			continue
		}
		if isPoisonAnswer(ip) {
			continue
		}
		out = append(out, ip.String())
	}
	return out, nil
}

// jsonQuery uses the JSON DNS API some resolvers offer.
func (r *Resolver) jsonQuery(ctx context.Context, u *url.URL, host string, qtype int, qtypeName string) ([]string, error) {
	q := u.Query()
	q.Set("name", host)
	q.Set("type", qtypeName)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	req.Header.Set("User-Agent", appName+"/"+version)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", u.Host, resp.StatusCode)
	}
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", u.Host, err)
	}
	var out []string
	for _, a := range parsed.Answer {
		if a.Type != qtype {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(a.Data))
		if ip == nil || isPoisonAnswer(ip) {
			continue
		}
		out = append(out, ip.String())
	}
	return out, nil
}

// DialContext dials addr using DoH resolution.
func (r *Resolver) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := r.LookupHost(ctx, host)
	dbg("resolve %s -> %v err=%v", host, ips, err)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 10 * time.Second}
	var lastErr error
	for _, ip := range ips {
		netw := "tcp4"
		if strings.Contains(ip, ":") {
			netw = "tcp6"
		}
		c, err := d.DialContext(ctx, netw, net.JoinHostPort(ip, port))
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no usable address for %s", host)
	}
	return nil, lastErr
}

// ResolveSummary is a human-readable helper used by "test".
func (r *Resolver) ResolveSummary(host string) string {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	sys, sysErr := net.DefaultResolver.LookupHost(ctx, host)
	doh, dohErr := r.LookupHost(ctx, host)
	short := func(in []string) string {
		if len(in) == 0 {
			return "-"
		}
		if len(in) > 2 {
			in = in[:2]
		}
		return strings.Join(in, ",")
	}
	s := short(sys)
	if sysErr != nil {
		s = "fail"
	}
	d := short(doh)
	if dohErr != nil {
		d = "fail"
	}
	return s + " -> " + d
}

// poisonNets are ranges a resolver should never answer with for a public name.
var poisonNets = mustCIDRs(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8",
)

// knownSinkholes are public block-page/sinkhole addresses used by ISPs and
// parental-control DNS (e.g. OpenDNS block pages).
var knownSinkholes = map[string]bool{
	"146.112.61.104": true, "146.112.61.105": true, "146.112.61.106": true,
	"146.112.61.107": true, "146.112.61.108": true, "146.112.61.109": true,
	"146.112.61.110": true, "1.1.1.1": false, "8.8.8.8": false,
}

func mustCIDRs(list ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(list))
	for _, c := range list {
		_, n, err := net.ParseCIDR(c)
		if err == nil {
			out = append(out, n)
		}
	}
	return out
}

func isPoisonAnswer(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && knownSinkholes[v4.String()] {
		return true
	}
	for _, n := range poisonNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func sortIPv4First(ips []string) {
	// stable partition without importing sort
	var v4, v6 []string
	for _, ip := range ips {
		if strings.Contains(ip, ":") {
			v6 = append(v6, ip)
		} else {
			v4 = append(v4, ip)
		}
	}
	copy(ips, append(v4, v6...))
}
