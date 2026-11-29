package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

func TestBuildDecoyHello(t *testing.T) {
	original := testClientHello("www.youtube.com")
	decoy := buildDecoyHello(original, "")
	if len(decoy) != len(original) {
		t.Fatalf("length changed: %d vs %d", len(decoy), len(original))
	}
	if bytes.Equal(decoy[11:43], original[11:43]) {
		t.Fatalf("ClientHello.random was not randomized")
	}
	if string(decoy) == string(original) {
		t.Fatalf("decoy is identical to the real hello")
	}
	info, err := parseHello(decoy)
	if err != nil {
		t.Fatalf("decoy does not parse: %v", err)
	}
	if got := string(decoy[info.sniStart() : info.sniStart()+info.sniLen]); got != "www.youtube.com" {
		t.Fatalf("SNI changed unexpectedly: %q", got)
	}
}

func TestBuildDecoyHelloFakeSNI(t *testing.T) {
	original := testClientHello("www.youtube.com")
	decoy := buildDecoyHello(original, "a.com")
	info, err := parseHello(decoy)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if info.sniLen != len("www.youtube.com") {
		t.Fatalf("sni length changed: %d", info.sniLen)
	}
	if got := string(decoy[info.sniStart() : info.sniStart()+5]); got != "a.com" {
		t.Fatalf("sni prefix = %q", got)
	}
}

func TestBuildFakePacket(t *testing.T) {
	local := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 40123}
	remote := &net.TCPAddr{IP: net.ParseIP("198.51.100.20"), Port: 443}
	payload := []byte("decoy")
	pkt := buildFakePacket(local, remote, payload, fakeOptions{TTL: 4})

	if len(pkt) != 20+20+len(payload) {
		t.Fatalf("packet length = %d", len(pkt))
	}
	if pkt[0] != 0x45 || pkt[9] != 6 {
		t.Fatalf("bad IP header: version=%x proto=%d", pkt[0], pkt[9])
	}
	if pkt[8] != 4 {
		t.Fatalf("TTL = %d, want 4", pkt[8])
	}
	if got := binary.BigEndian.Uint16(pkt[2:4]); int(got) != len(pkt) {
		t.Fatalf("total length field = %d", got)
	}
	if !bytes.Equal(pkt[12:16], local.IP.To4()) || !bytes.Equal(pkt[16:20], remote.IP.To4()) {
		t.Fatalf("addresses wrong")
	}
	tcp := pkt[20:]
	if got := binary.BigEndian.Uint16(tcp[0:2]); int(got) != local.Port {
		t.Fatalf("source port = %d", got)
	}
	if got := binary.BigEndian.Uint16(tcp[2:4]); int(got) != remote.Port {
		t.Fatalf("dest port = %d", got)
	}
	if off := int(tcp[12] >> 4); off != 5 {
		t.Fatalf("data offset = %d, want 5", off)
	}
	if tcp[13] != 0x08 {
		t.Fatalf("flags = %#x, want PSH without ACK", tcp[13])
	}
	if !bytes.Equal(tcp[20:], payload) {
		t.Fatalf("payload mismatch")
	}
	if ipChecksum(pkt[:20]) != 0 {
		t.Fatalf("IP checksum invalid")
	}
	if tcpChecksum(local.IP.To4(), remote.IP.To4(), tcp) != 0 {
		t.Fatalf("TCP checksum invalid")
	}
}

func TestBuildFakePacketMD5(t *testing.T) {
	local := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 40123}
	remote := &net.TCPAddr{IP: net.ParseIP("198.51.100.20"), Port: 443}
	pkt := buildFakePacket(local, remote, []byte("x"), fakeOptions{TTL: 8, MD5: true})
	tcp := pkt[20:]
	if off := int(tcp[12] >> 4); off != 10 {
		t.Fatalf("data offset = %d, want 10", off)
	}
	if tcp[20] != 19 || tcp[21] != 18 {
		t.Fatalf("MD5 option missing: %v", tcp[20:22])
	}
	if ipChecksum(pkt[:20]) != 0 {
		t.Fatalf("IP checksum invalid")
	}
	if tcpChecksum(local.IP.To4(), remote.IP.To4(), tcp) != 0 {
		t.Fatalf("TCP checksum invalid")
	}
}

func TestFakeStrategyNeedsRoot(t *testing.T) {
	st, ok := ParseStrategy("fake")
	if !ok {
		t.Fatalf("fake should parse")
	}
	if !st.RequiresRoot() {
		t.Fatalf("fake must require root")
	}
	combined, ok := ParseStrategy("fake/tlsrec:-1+sni_end")
	if !ok || !combined.RequiresRoot() {
		t.Fatalf("chained fake should require root")
	}
	plain, _ := ParseStrategy("tlsrec")
	if plain.RequiresRoot() {
		t.Fatalf("tlsrec must not require root")
	}
}

func TestCandidatesHonourPrivileges(t *testing.T) {
	for _, raw := range strategyCandidates() {
		st, ok := ParseStrategy(raw)
		if !ok {
			t.Fatalf("candidate %q does not parse", raw)
		}
		if st.RequiresRoot() && !hasNetRaw() {
			t.Fatalf("candidate %q needs root but was offered without it", raw)
		}
	}
}

func TestPrivilegeSummary(t *testing.T) {
	if privilegeSummary() == "" {
		t.Fatalf("empty privilege summary")
	}
}
