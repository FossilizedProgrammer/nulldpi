package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// SocksServer is a SOCKS5 (RFC 1928) front-end for the same userspace desync
// engine the HTTP proxy uses. Only CONNECT is implemented, and only localhost
// clients are expected (the listener binds 127.0.0.1). No privileges needed.
// Optional username/password auth (RFC 1929) is available.
type SocksServer struct {
	ln       net.Listener
	strategy Strategy
	resolver *Resolver
	user     string
	pass     string
	fakeOpts fakeOptions
}

func NewSocksServer(addr string, st Strategy, resolver *Resolver) (*SocksServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &SocksServer{ln: ln, strategy: st, resolver: resolver}, nil
}

func (s *SocksServer) Addr() string { return s.ln.Addr().String() }

func (s *SocksServer) Serve() error {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if isClosedErr(err) {
				return nil
			}
			return err
		}
		go s.handle(c)
	}
}

func (s *SocksServer) Close() error { return s.ln.Close() }

func isClosedErr(err error) bool {
	return err != nil && (err == net.ErrClosed || err.Error() == "use of closed network connection")
}

func (s *SocksServer) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))

	if err := s.socksGreeting(c); err != nil {
		dbg("socks greeting: %v", err)
		return
	}

	target, err := socksRequest(c)
	if err != nil {
		dbg("socks request: %v", err)
		return
	}
	dbg("socks CONNECT %s", target)

	up, err := s.resolver.DialContext(context.Background(), "tcp", target)
	if err != nil {
		dbg("socks dial %s: %v", target, err)
		_ = socksReply(c, 0x05) // connection refused
		return
	}
	defer up.Close()
	if tc, ok := up.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}

	if err := socksReply(c, 0x00); err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})

	forwardFirstPayload(c, up, target, s.strategy, true, s.fakeOpts)
}

// socksGreeting performs the method negotiation: no-auth by default, or
// username/password when the server was configured with credentials.
func (s *SocksServer) socksGreeting(c net.Conn) error {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return err
	}
	if hdr[0] != 0x05 {
		return fmt.Errorf("unsupported SOCKS version %d", hdr[0])
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(c, methods); err != nil {
		return err
	}

	want := byte(0x00)
	if s.user != "" {
		want = 0x02
	}
	for _, m := range methods {
		if m == want {
			if _, err := c.Write([]byte{0x05, want}); err != nil {
				return err
			}
			if want == 0x02 {
				return s.socksAuth(c)
			}
			return nil
		}
	}
	_, _ = c.Write([]byte{0x05, 0xff})
	return fmt.Errorf("client offered no acceptable method")
}

// socksAuth implements RFC 1929 username/password authentication.
func (s *SocksServer) socksAuth(c net.Conn) error {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return err
	}
	if hdr[0] != 0x01 {
		return fmt.Errorf("unsupported auth version %d", hdr[0])
	}
	user := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(c, user); err != nil {
		return err
	}
	pl := make([]byte, 1)
	if _, err := io.ReadFull(c, pl); err != nil {
		return err
	}
	pass := make([]byte, int(pl[0]))
	if _, err := io.ReadFull(c, pass); err != nil {
		return err
	}
	if string(user) != s.user || string(pass) != s.pass {
		_, _ = c.Write([]byte{0x01, 0x01})
		return fmt.Errorf("invalid credentials")
	}
	_, err := c.Write([]byte{0x01, 0x00})
	return err
}

// socksRequest reads a CONNECT request and returns "host:port".
func socksRequest(c net.Conn) (string, error) {
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil {
		return "", err
	}
	if req[0] != 0x05 {
		return "", fmt.Errorf("unsupported SOCKS version %d", req[0])
	}
	if req[1] != 0x01 { // CONNECT only
		_ = socksReply(c, 0x07) // command not supported
		return "", fmt.Errorf("unsupported command %d", req[1])
	}

	var host string
	switch req[3] {
	case 0x01: // IPv4
		ip := make([]byte, 4)
		if _, err := io.ReadFull(c, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 0x04: // IPv6
		ip := make([]byte, 16)
		if _, err := io.ReadFull(c, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 0x03: // domain name
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			return "", err
		}
		name := make([]byte, int(l[0]))
		if _, err := io.ReadFull(c, name); err != nil {
			return "", err
		}
		host = string(name)
	default:
		_ = socksReply(c, 0x08) // address type not supported
		return "", fmt.Errorf("unsupported address type %d", req[3])
	}

	p := make([]byte, 2)
	if _, err := io.ReadFull(c, p); err != nil {
		return "", err
	}
	port := int(p[0])<<8 | int(p[1])
	if host == "" || port == 0 {
		return "", fmt.Errorf("invalid target")
	}
	return net.JoinHostPort(host, fmt.Sprintf("%d", port)), nil
}

// socksReply writes a reply with a zero bound address.
func socksReply(c net.Conn, code byte) error {
	_, err := c.Write([]byte{0x05, code, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	return err
}
