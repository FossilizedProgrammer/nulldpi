package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
)

// fakeOptions configures the decoy packet that is injected before the real
// ClientHello when the "fake" strategy is used with enough privileges.
type fakeOptions struct {
	TTL int    // TTL of the decoy (low enough to die before the server)
	MD5 bool   // add the TCP MD5 signature option (servers drop such segments)
	SNI string // replace the SNI in the decoy with this name
}

func (o fakeOptions) ttl() int {
	if o.TTL <= 0 {
		return 4
	}
	return o.TTL
}

// hasNetRaw reports whether this process can open a raw socket. Root or the
// CAP_NET_RAW capability is required; everything else in the proxy works
// without it.
func hasNetRaw() bool {
	if os.Geteuid() == 0 {
		return true
	}
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "CapEff:") {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "CapEff:")), 16, 64)
		if err != nil {
			return false
		}
		const capNetRaw = 13
		return v&(1<<capNetRaw) != 0
	}
	return false
}

// privilegeSummary is shown by "status".
func privilegeSummary() string {
	if os.Geteuid() == 0 {
		return "root (all techniques enabled)"
	}
	if hasNetRaw() {
		return "CAP_NET_RAW (fake packets enabled)"
	}
	return "unprivileged (userspace techniques only)"
}

// injectFake sends one decoy ClientHello with a random sequence number and a low
// TTL. The server drops it (wrong sequence, expired TTL), but the DPI in the
// middle sees a plausible handshake. This needs a raw socket and is therefore
// reserved for root/CAP_NET_RAW.
func injectFake(c net.Conn, payload []byte, opts fakeOptions) error {
	tcp, ok := c.(*net.TCPConn)
	if !ok {
		return errors.New("fake: not a TCP connection")
	}
	if !hasNetRaw() {
		return errors.New("fake: requires root or CAP_NET_RAW")
	}
	la, ok := tcp.LocalAddr().(*net.TCPAddr)
	if !ok {
		return errors.New("fake: no local address")
	}
	ra, ok := tcp.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return errors.New("fake: no remote address")
	}
	if la.IP.To4() == nil || ra.IP.To4() == nil {
		return errors.New("fake: only IPv4 is supported")
	}

	decoy := buildDecoyHello(payload, opts.SNI)
	if len(decoy) == 0 {
		return errors.New("fake: cannot build a decoy")
	}
	pkt := buildFakePacket(la, ra, decoy, opts)
	return sendRawPacket(pkt, ra.IP.To4().String())
}

// buildDecoyHello randomizes the fields a filter could compare against the real
// handshake, so the decoy is not obviously a duplicate.
func buildDecoyHello(payload []byte, sni string) []byte {
	if len(payload) < 44 {
		return nil
	}
	out := append([]byte(nil), payload...)
	// ClientHello.random lives at record(5) + handshake(4) + version(2).
	if len(out) >= 43 {
		fillRandom(out[11:43])
	}
	// Session id: length byte at 43, data after it.
	if len(out) > 44 {
		sidLen := int(out[43])
		if sidLen > 0 && 44+sidLen <= len(out) {
			fillRandom(out[44 : 44+sidLen])
		}
	}
	if sni != "" {
		if info, err := parseHello(out); err == nil {
			if pos := info.sniStart(); pos >= 0 && len(sni) <= info.sniLen {
				copy(out[pos:], sni)
				fillRandomLetters(out[pos+len(sni) : pos+info.sniLen])
			}
		}
	}
	return out
}

func fillRandom(b []byte) {
	if len(b) == 0 {
		return
	}
	_, _ = rand.Read(b)
}

func fillRandomLetters(b []byte) {
	for i := range b {
		b[i] = 'a' + byte(randomByte()%26)
	}
}

func randomByte() byte {
	var one [1]byte
	_, _ = rand.Read(one[:])
	return one[0]
}

func randomUint32() uint32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return binary.BigEndian.Uint32(b[:])
}

// buildFakePacket builds a complete IPv4 + TCP segment carrying b. The segment
// deliberately has no ACK flag: RFC 793 says an established receiver drops such
// a segment silently, while DPI still inspects the payload, so the decoy never
// disturbs the real connection.
func buildFakePacket(local, remote *net.TCPAddr, b []byte, opts fakeOptions) []byte {
	tcpOpts := []byte{}
	if opts.MD5 {
		// TCP MD5 signature option: kind 19, length 18, 16 zero bytes,
		// padded with two NOPs so the header stays 4-byte aligned.
		tcpOpts = make([]byte, 20)
		tcpOpts[0] = 19
		tcpOpts[1] = 18
		tcpOpts[18] = 1
		tcpOpts[19] = 1
	}
	tcpHdrLen := 20 + len(tcpOpts)
	dataOff := tcpHdrLen / 4

	tcp := make([]byte, tcpHdrLen+len(b))
	binary.BigEndian.PutUint16(tcp[0:2], uint16(local.Port))
	binary.BigEndian.PutUint16(tcp[2:4], uint16(remote.Port))
	binary.BigEndian.PutUint32(tcp[4:8], randomUint32()) // sequence
	binary.BigEndian.PutUint32(tcp[8:12], 0)             // ack
	tcp[12] = byte(dataOff << 4)
	tcp[13] = 0x08                                 // PSH, no ACK
	binary.BigEndian.PutUint16(tcp[14:16], 0xFFFF) // window
	copy(tcp[20:], tcpOpts)
	copy(tcp[tcpHdrLen:], b)

	ip := make([]byte, 20)
	ip[0] = 0x45
	ip[1] = 0
	binary.BigEndian.PutUint16(ip[2:4], uint16(20+len(tcp)))
	binary.BigEndian.PutUint16(ip[4:6], uint16(randomUint32()&0xFFFF))
	binary.BigEndian.PutUint16(ip[6:8], 0x4000) // don't fragment
	ip[8] = byte(opts.ttl())
	ip[9] = 6 // TCP
	copy(ip[12:16], local.IP.To4())
	copy(ip[16:20], remote.IP.To4())

	binary.BigEndian.PutUint16(ip[10:12], ipChecksum(ip[:20]))
	binary.BigEndian.PutUint16(tcp[16:18], tcpChecksum(local.IP.To4(), remote.IP.To4(), tcp))

	return append(ip, tcp...)
}

func ipChecksum(hdr []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(hdr); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(hdr[i : i+2]))
	}
	if len(hdr)%2 == 1 {
		sum += uint32(hdr[len(hdr)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}
	return ^uint16(sum)
}

func tcpChecksum(src, dst, tcp []byte) uint16 {
	var sum uint32
	ph := make([]byte, 12)
	copy(ph[0:4], src)
	copy(ph[4:8], dst)
	ph[9] = 6
	binary.BigEndian.PutUint16(ph[10:12], uint16(len(tcp)))
	for i := 0; i+1 < len(ph); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(ph[i : i+2]))
	}
	for i := 0; i+1 < len(tcp); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(tcp[i : i+2]))
	}
	if len(tcp)%2 == 1 {
		sum += uint32(tcp[len(tcp)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}
	return ^uint16(sum)
}
