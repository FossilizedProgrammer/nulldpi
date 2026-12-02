package cli

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func testClientHello(host string) []byte {
	sni := []byte(host)
	be16 := func(n int) []byte { return []byte{byte(n >> 8), byte(n)} }
	ext := []byte{0x00, 0x00}
	ext = append(ext, be16(2+1+2+len(sni))...)
	ext = append(ext, be16(1+2+len(sni))...)
	ext = append(ext, 0x00)
	ext = append(ext, be16(len(sni))...)
	ext = append(ext, sni...)

	body := []byte{0x03, 0x03}
	body = append(body, make([]byte, 32)...)
	body = append(body, 0x00)       // session id length
	body = append(body, 0x00, 0x02) // cipher suites length
	body = append(body, 0x13, 0x01)
	body = append(body, 0x01, 0x00) // compression
	body = append(body, byte(len(ext)>>8), byte(len(ext)))
	body = append(body, ext...)

	hs := []byte{0x01, byte(len(body) >> 16), byte(len(body) >> 8), byte(len(body))}
	hs = append(hs, body...)

	rec := []byte{0x16, 0x03, 0x01, byte(len(hs) >> 8), byte(len(hs))}
	return append(rec, hs...)
}

func concat(chunks []Chunk) []byte {
	var out []byte
	for _, c := range chunks {
		out = append(out, c.Data...)
	}
	return out
}

// handshakeBytes strips TLS record headers, returning the concatenated
// handshake payload.
func handshakeBytes(b []byte) []byte {
	var out []byte
	for len(b) >= 5 {
		n := int(b[3])<<8 | int(b[4])
		if 5+n > len(b) {
			break
		}
		out = append(out, b[5:5+n]...)
		b = b[5+n:]
	}
	return out
}

func TestStrategiesPreserveStream(t *testing.T) {
	hello := testClientHello("www.youtube.com")
	cases := []string{
		"sni-split",
		"split:1",
		"split:+sni",
		"split:1,3,7",
		"chunk:5",
		"first-byte",
		"tlsrec",
		"tlsrec:-1+sni_end",
		"tlsrec:+sni",
		"tlsrec/disorder:+sni",
		"tlsminor:1/split:+sni",
	}
	for _, name := range cases {
		st, ok := ParseStrategy(name)
		if !ok {
			t.Fatalf("%s: parse failed", name)
		}
		chunks, _ := st.Chunks(hello)
		if len(chunks) == 0 {
			t.Fatalf("%s: expected chunks", name)
		}
		if !bytes.Equal(handshakeBytes(concat(chunks)), handshakeBytes(hello)) {
			t.Errorf("%s: handshake changed (%d vs %d bytes)", name, len(handshakeBytes(concat(chunks))), len(handshakeBytes(hello)))
		}
	}
}

func TestDisorderDropsFirst(t *testing.T) {
	hello := testClientHello("x.com")
	st, _ := ParseStrategy("disorder:+sni")
	chunks, _ := st.Chunks(hello)
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(chunks))
	}
	if !bytes.Equal(concat(chunks), hello) {
		t.Fatalf("disorder changed the byte order")
	}
	if !chunks[0].Drop {
		t.Fatalf("first chunk should carry TTL=1")
	}
	if chunks[1].Drop {
		t.Fatalf("second chunk must reach the server")
	}
}

func TestOOBSetsUrgent(t *testing.T) {
	hello := testClientHello("telegram.org")
	st, _ := ParseStrategy("oob:+sni")
	chunks, _ := st.Chunks(hello)
	if len(chunks) < 2 {
		t.Fatalf("expected split")
	}
	if chunks[0].OOB {
		t.Errorf("first chunk must be normal")
	}
	if !chunks[1].OOB {
		t.Errorf("second chunk must be preceded by the urgent byte")
	}
	if !bytes.Equal(concat(chunks), hello) {
		t.Errorf("oob changed the stream")
	}
}

func TestSplitAtSNI(t *testing.T) {
	hello := testClientHello("www.youtube.com")
	info, err := parseHello(hello)
	if err != nil || info.sniLen != len("www.youtube.com") {
		t.Fatalf("parseHello: %v sniLen=%d", err, info.sniLen)
	}
	st, _ := ParseStrategy("split:+sni")
	chunks, _ := st.Chunks(hello)
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks")
	}
	if len(chunks[0].Data) != info.sniStart() {
		t.Fatalf("split at %d, want SNI start %d", len(chunks[0].Data), info.sniStart())
	}
	if !bytes.Equal(chunks[0].Data, hello[:info.sniStart()]) {
		t.Fatalf("first chunk is not the prefix")
	}
}

func TestTLSRecCutsHandshake(t *testing.T) {
	hello := testClientHello("www.youtube.com")
	st, _ := ParseStrategy("tlsrec")
	chunks, _ := st.Chunks(hello)
	if len(chunks) != 2 {
		t.Fatalf("expected 2 records")
	}
	for i, c := range chunks {
		if c.Data[0] != 0x16 {
			t.Fatalf("chunk %d is not a TLS record", i)
		}
	}
	if !bytes.Equal(handshakeBytes(concat(chunks)), handshakeBytes(hello)) {
		t.Fatalf("handshake changed across re-framing")
	}
	if !bytes.Equal(handshakeBytes(chunks[0].Data), handshakeBytes(hello)[:len(handshakeBytes(chunks[0].Data))]) {
		t.Fatalf("record 1 payload is not the handshake prefix")
	}
}

func TestTLSMinorRewrite(t *testing.T) {
	hello := testClientHello("x.com")
	st, _ := ParseStrategy("tlsminor:3")
	chunks, _ := st.Chunks(hello)
	if len(chunks) != 1 {
		t.Fatalf("expected single chunk")
	}
	if chunks[0].Data[2] != 3 {
		t.Fatalf("minor version = %d, want 3", chunks[0].Data[2])
	}
	if chunks[0].Data[1] != hello[1] {
		t.Fatalf("major version changed")
	}
}

func TestParsePositions(t *testing.T) {
	good := []string{"1", "+sni", "sni_mid", "-1+sni_end", "3+host", "mid", "end", "null", "sni"}
	for _, s := range good {
		if _, ok := parsePosExpr(s); !ok {
			t.Errorf("%q should parse", s)
		}
	}
	bad := []string{"", "nope", "sni+"}
	for _, s := range bad {
		if _, ok := parsePosExpr(s); ok {
			t.Errorf("%q should not parse", s)
		}
	}
}

func TestHTTPHostOffset(t *testing.T) {
	req := []byte("GET http://example.com/x HTTP/1.1\r\nHost: example.com\r\n\r\n")
	off := httpHostOffset(req)
	if off < 0 || string(req[off:off+len("example.com")]) != "example.com" {
		t.Fatalf("host offset = %d", off)
	}
	if httpHostOffset([]byte("not http")) != -1 {
		t.Fatalf("non-HTTP request should have no host offset")
	}
}

func TestPoisonAnswers(t *testing.T) {
	bad := []string{"10.10.34.36", "127.0.0.1", "0.0.0.0", "192.168.1.1", "146.112.61.107", "::1", "fe80::1"}
	for _, s := range bad {
		if !isPoisonAnswer(net.ParseIP(s)) {
			t.Errorf("%s should be treated as poisoned", s)
		}
	}
	good := []string{"1.1.1.1", "142.251.151.4", "2606:4700:4700::1111"}
	for _, s := range good {
		if isPoisonAnswer(net.ParseIP(s)) {
			t.Errorf("%s should be accepted", s)
		}
	}
}

// A platform with no urgent-data path. An oob step there must not turn into two
// back-to-back writes (which a DPI reads as one handshake): it becomes a split
// with a gap between the pieces.
func TestOobDegradesToADelayedSplitWithoutUrgentData(t *testing.T) {
	saved := oobAvailable
	oobAvailable = false
	defer func() { oobAvailable = saved }()

	st, ok := ParseStrategy("oob:+sni")
	if !ok {
		t.Fatal("oob:+sni should parse")
	}
	chunks, delay := st.Chunks(testClientHello("www.youtube.com"))
	if len(chunks) < 2 {
		t.Fatalf("expected a split, got %d chunk(s)", len(chunks))
	}
	for _, ch := range chunks {
		if ch.OOB {
			t.Fatal("urgent byte set on a platform that cannot send one")
		}
	}
	if delay != 12*time.Millisecond {
		t.Fatalf("expected a 12ms gap between pieces, got %v", delay)
	}
}

func TestInvalidStrategies(t *testing.T) {
	for _, s := range []string{"bogus", "split:abc", "tlsminor:999", "oob:sni_nope"} {
		if _, ok := ParseStrategy(s); ok {
			t.Errorf("%q should be rejected", s)
		}
	}
}
