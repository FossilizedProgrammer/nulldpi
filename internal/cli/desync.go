package cli

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Chunk is one piece of the first client payload as it should be written to the
// upstream connection.
//
//	OOB  - send one urgent filler byte with MSG_OOB before this chunk; the
//	       byte leaves the peer's stream, so the payload stays intact.
//	Drop - send this chunk with TTL=1 so the server never sees it and the
//	       kernel retransmits it after the later data has arrived.
type Chunk struct {
	Data []byte
	OOB  bool
	Drop bool
}

// posExpr is a split position relative to a named anchor:
// "sni", "sni_mid", "sni_end", "host", "mid", "end", "null" or an absolute
// offset, optionally with a +/- offset such as "3+sni" or "-1+sni_end".
type posExpr struct {
	base string
	off  int
}

type step struct {
	kind  string
	exprs []posExpr
	size  int
	ver   int
}

// Strategy describes a userspace DPI-evasion transform applied to the first
// client payload of a proxied connection (normally the TLS ClientHello).
// Steps are chained with "/", e.g. "tlsrec:-1+sni_end/disorder:+sni".
type Strategy struct {
	Name  string
	Raw   string
	Delay time.Duration
	Steps []step
	Fake  bool // inject a decoy ClientHello before the real payload
}

func ParseStrategy(s string) (Strategy, bool) {
	raw := strings.TrimSpace(strings.ToLower(s))
	if raw == "" {
		raw = "sni-split"
	}
	st := Strategy{Raw: raw}
	for _, part := range strings.Split(raw, "/") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		parsed, ok := parseStep(part, &st)
		if !ok {
			return st, false
		}
		if len(st.Steps) == 0 {
			st.Name = parsed.kind
		}
		st.Steps = append(st.Steps, parsed)
	}
	if len(st.Steps) == 0 {
		return st, false
	}
	for _, step := range st.Steps {
		if step.kind == "fake" {
			st.Fake = true
		}
	}
	return st, true
}

// RequiresRoot reports whether the strategy needs to inject raw packets. The
// proxy refuses these strategies when it runs without root/CAP_NET_RAW.
func (s Strategy) RequiresRoot() bool { return s.Fake }

func parseMS(v string) (time.Duration, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(n) * time.Millisecond, true
}

func parseExprList(s string) []posExpr {
	var out []posExpr
	for _, part := range strings.Split(s, ",") {
		e, ok := parsePosExpr(part)
		if !ok {
			return nil
		}
		out = append(out, e)
	}
	return out
}

func parseStep(part string, st *Strategy) (step, bool) {
	fields := strings.Split(part, ":")
	name := strings.TrimSpace(fields[0])
	args := fields[1:]
	setDelay := func(v string) bool {
		d, ok := parseMS(v)
		if !ok {
			return false
		}
		if d > st.Delay {
			st.Delay = d
		}
		return true
	}

	switch name {
	case "none":
		return step{kind: "none"}, len(args) == 0

	case "first-byte":
		return step{kind: "split", exprs: []posExpr{{base: "abs", off: 1}}}, len(args) == 0

	case "sni-split":
		if len(args) > 0 && !setDelay(args[0]) {
			return step{}, false
		}
		return step{kind: "split", exprs: []posExpr{{base: "sni_mid"}}}, true

	case "fake":
		if len(args) > 0 && !setDelay(args[0]) {
			return step{}, false
		}
		return step{kind: "fake"}, true

	case "split", "disorder", "oob":
		s := step{kind: name}
		if len(args) == 0 {
			s.exprs = []posExpr{{base: "sni_mid"}}
			return s, true
		}
		s.exprs = parseExprList(args[0])
		if len(s.exprs) == 0 {
			return step{}, false
		}
		if len(args) > 1 && !setDelay(args[1]) {
			return step{}, false
		}
		return s, true

	case "tlsrec":
		s := step{kind: "tlsrec"}
		if len(args) == 0 {
			s.exprs = []posExpr{{base: "sni_mid"}}
			return s, true
		}
		s.exprs = parseExprList(args[0])
		if len(s.exprs) == 0 {
			return step{}, false
		}
		if len(args) > 1 && !setDelay(args[1]) {
			return step{}, false
		}
		return s, true

	case "chunk":
		if len(args) == 0 {
			return step{}, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(args[0]))
		if err != nil || n < 1 {
			return step{}, false
		}
		s := step{kind: "chunk", size: n}
		if len(args) > 1 && !setDelay(args[1]) {
			return step{}, false
		}
		return s, true

	case "tlsminor":
		if len(args) == 0 {
			return step{}, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(args[0]))
		if err != nil || n < 0 || n > 255 {
			return step{}, false
		}
		return step{kind: "tlsminor", ver: n}, true
	}
	return step{}, false
}

var posBases = []string{"sni_mid", "sni_end", "sni", "host", "mid", "end", "null"}

func parsePosExpr(s string) (posExpr, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return posExpr{}, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return posExpr{base: "abs", off: n}, true
	}
	for _, b := range posBases {
		if strings.HasPrefix(s, b) {
			rest := s[len(b):]
			if rest == "" {
				return posExpr{base: b}, true
			}
			if n, err := strconv.Atoi(rest); err == nil {
				return posExpr{base: b, off: n}, true
			}
			return posExpr{}, false
		}
	}
	// "+base" means base with no offset.
	if strings.HasPrefix(s, "+") {
		for _, b := range posBases {
			if s[1:] == b {
				return posExpr{base: b}, true
			}
		}
	}
	// "offset+base", e.g. "3+sni" or "-1+sni_end".
	if i := strings.LastIndex(s, "+"); i > 0 {
		if n, err := strconv.Atoi(s[:i]); err == nil {
			for _, b := range posBases {
				if s[i+1:] == b {
					return posExpr{base: b, off: n}, true
				}
			}
		}
	}
	return posExpr{}, false
}

func (e posExpr) resolve(n int, info *tlsHello, hostStart int) int {
	sni := -1
	sniLen := 0
	if info != nil {
		sni = info.sniStart()
		sniLen = info.sniLen
	}
	switch e.base {
	case "abs":
		return e.off
	case "sni":
		if sni >= 0 {
			return sni + e.off
		}
	case "sni_mid":
		if sni >= 0 && sniLen > 0 {
			return sni + sniLen/2 + e.off
		}
	case "sni_end":
		if sni >= 0 && sniLen > 0 {
			return sni + sniLen + e.off
		}
	case "host":
		if hostStart >= 0 {
			return hostStart + e.off
		}
	case "mid":
		return n/2 + e.off
	case "end":
		return n - 1 + e.off
	case "null":
		return e.off
	}
	return -1
}

// Chunks returns the pieces to write, in send order, and the delay between
// them. A nil result means "write the payload unchanged".
// oobAvailable is the platform's urgent-data support as a variable, so a test can
// exercise the Windows fallback on any host.
var oobAvailable = oobSupported()

func (s Strategy) Chunks(b []byte) ([]Chunk, time.Duration) {
	if len(b) < 2 || len(s.Steps) == 0 {
		return nil, 0
	}
	info, _ := parseHello(b)
	hostStart := httpHostOffset(b)

	payload := b
	shiftAt := -1
	recBoundary := -1
	// An oob step on a platform without urgent data becomes a split; the gap
	// between the pieces is what keeps the DPI from reading them as one write.
	fallbackDelay := time.Duration(0)

	// Byte-level transforms first, so positions below refer to the original
	// buffer and are adjusted after re-framing.
	for _, st := range s.Steps {
		switch st.kind {
		case "tlsminor":
			if len(payload) > 2 && payload[0] == 0x16 {
				cp := append([]byte(nil), payload...)
				cp[2] = byte(st.ver)
				payload = cp
			}
		case "tlsrec":
			if info == nil || !info.hsComplete || len(info.records) != 1 || len(info.hs) < 6 {
				continue
			}
			pos := resolveFirst(st.exprs, len(b), info, hostStart)
			rel := pos - 5
			if rel < 1 || rel >= len(info.hs) {
				continue
			}
			payload = reframe(payload, info.hs[:rel], info.hs[rel:])
			shiftAt = 5 + rel
			recBoundary = 5 + rel
		}
	}

	chunks := []Chunk{{Data: payload}}
	segmented := false
	if recBoundary > 0 && recBoundary < len(payload) {
		chunks = []Chunk{{Data: payload[:recBoundary]}, {Data: payload[recBoundary:]}}
		segmented = true
	}

	for _, st := range s.Steps {
		switch st.kind {
		case "chunk":
			segmented = true
			chunks = chunkChunks(chunks, st.size)
		case "split", "disorder", "oob":
			segmented = true
			offs := make([]int, 0, len(st.exprs))
			for _, e := range st.exprs {
				p := e.resolve(len(b), info, hostStart)
				if p < 0 {
					continue
				}
				if shiftAt >= 0 && p > shiftAt {
					p += 5
				}
				offs = append(offs, p)
			}
			chunks = cutChunks(chunks, offs)
			switch st.kind {
			case "disorder":
				// Write order equals TCP sequence order, so the only way to
				// reorder is to let the first piece die (TTL=1) and have the
				// kernel retransmit it after the rest has arrived. The DPI
				// sees the pieces out of order, the server reassembles them.
				if len(chunks) > 1 {
					chunks[0].Drop = true
				}
			case "oob":
				if len(chunks) > 1 {
					if oobAvailable {
						chunks[1].OOB = true
					} else {
						fallbackDelay = 12 * time.Millisecond
					}
				}
			}
		}
	}

	if !segmented && bytes.Equal(payload, b) {
		return nil, 0
	}
	if len(chunks) == 1 && bytes.Equal(chunks[0].Data, b) {
		return nil, 0
	}
	delay := s.Delay
	if fallbackDelay > delay {
		delay = fallbackDelay
	}
	return chunks, delay
}

func resolveFirst(exprs []posExpr, n int, info *tlsHello, hostStart int) int {
	if len(exprs) == 0 {
		exprs = []posExpr{{base: "sni_mid"}}
	}
	for _, e := range exprs {
		if p := e.resolve(n, info, hostStart); p >= 0 {
			return p
		}
	}
	return -1
}

func reframe(payload, part1, part2 []byte) []byte {
	major, minor := payload[1], payload[2]
	out := append([]byte(nil), buildRecord(major, minor, part1)...)
	out = append(out, buildRecord(major, minor, part2)...)
	return out
}

func buildRecord(major, minor byte, payload []byte) []byte {
	out := make([]byte, 5+len(payload))
	out[0] = 0x16
	out[1] = major
	out[2] = minor
	binary.BigEndian.PutUint16(out[3:5], uint16(len(payload)))
	copy(out[5:], payload)
	return out
}

// cutChunks splits chunks at absolute offsets (1-based byte positions inside
// the concatenated payload), preserving data and the OOB flag.
func cutChunks(chunks []Chunk, offs []int) []Chunk {
	if len(offs) == 0 || len(chunks) == 0 {
		return chunks
	}
	sort.Ints(offs)
	var out []Chunk
	base := 0
	for _, ch := range chunks {
		start, end := base, base+len(ch.Data)
		cur := 0
		for _, o := range offs {
			if o <= start || o >= end {
				continue
			}
			out = append(out, Chunk{Data: ch.Data[cur : o-start], OOB: ch.OOB})
			cur = o - start
		}
		if cur < len(ch.Data) {
			out = append(out, Chunk{Data: ch.Data[cur:], OOB: ch.OOB})
		}
		base = end
	}
	if len(out) == 0 {
		return chunks
	}
	return out
}

func chunkChunks(chunks []Chunk, size int) []Chunk {
	if size < 1 {
		return chunks
	}
	var out []Chunk
	for _, ch := range chunks {
		for i := 0; i < len(ch.Data); i += size {
			end := i + size
			if end > len(ch.Data) {
				end = len(ch.Data)
			}
			out = append(out, Chunk{Data: ch.Data[i:end], OOB: ch.OOB})
		}
	}
	return out
}

type tlsRecord struct {
	start  int
	payLen int
}

type tlsHello struct {
	records    []tlsRecord
	hs         []byte
	hsComplete bool
	sniHs      int // index of SNI hostname inside hs, -1 when absent
	sniLen     int
}

func (t *tlsHello) sniStart() int {
	if t.sniLen == 0 || t.sniHs < 0 {
		return -1
	}
	return t.absOf(t.sniHs)
}

// absOf maps an index in the concatenated handshake bytes to its absolute
// offset in the buffer, which matters when the ClientHello spans records.
func (t *tlsHello) absOf(hsIdx int) int {
	acc := 0
	for _, r := range t.records {
		if hsIdx < acc+r.payLen {
			return r.start + 5 + (hsIdx - acc)
		}
		acc += r.payLen
	}
	return -1
}

var errNotTLS = errors.New("not a TLS handshake record")

// parseHello parses the ClientHello, following it across multiple TLS records
// (post-quantum Chrome hellos are routinely split over several records).
func parseHello(b []byte) (*tlsHello, error) {
	if len(b) < 9 || b[0] != 0x16 {
		return nil, errNotTLS
	}
	t := &tlsHello{sniHs: -1}
	pos := 0
	hsLen := 0
	for pos+5 <= len(b) {
		if b[pos] != 0x16 {
			break
		}
		n := int(b[pos+3])<<8 | int(b[pos+4])
		if pos+5+n > len(b) {
			break
		}
		t.records = append(t.records, tlsRecord{start: pos, payLen: n})
		t.hs = append(t.hs, b[pos+5:pos+5+n]...)
		pos += 5 + n
		if len(t.hs) >= 4 {
			if hsLen == 0 {
				hsLen = int(t.hs[1])<<16 | int(t.hs[2])<<8 | int(t.hs[3])
			}
			if len(t.hs) >= 4+hsLen {
				t.hsComplete = true
				break
			}
		}
	}
	if len(t.hs) < 4 || t.hs[0] != 0x01 {
		return nil, errNotTLS
	}
	if hsLen == 0 {
		hsLen = int(t.hs[1])<<16 | int(t.hs[2])<<8 | int(t.hs[3])
	}
	body := t.hs[4:]

	p := 0
	if len(body) < 2+32+1 {
		return t, nil
	}
	p = 2 + 32
	sidLen := int(body[p])
	p++
	if p+sidLen > len(body) {
		return t, nil
	}
	p += sidLen

	if p+2 > len(body) {
		return t, nil
	}
	csLen := int(body[p])<<8 | int(body[p+1])
	p += 2
	if p+csLen > len(body) {
		return t, nil
	}
	p += csLen

	if p+1 > len(body) {
		return t, nil
	}
	compLen := int(body[p])
	p++
	if p+compLen > len(body) {
		return t, nil
	}
	p += compLen

	if p+2 > len(body) {
		return t, nil
	}
	extLen := int(body[p])<<8 | int(body[p+1])
	p += 2
	end := p + extLen
	if end > len(body) {
		end = len(body)
	}

	for p+4 <= end {
		typ := int(body[p])<<8 | int(body[p+1])
		l := int(body[p+2])<<8 | int(body[p+3])
		p += 4
		if p+l > end {
			break
		}
		if typ == 0 && l >= 5 {
			d := body[p : p+l]
			listLen := int(d[0])<<8 | int(d[1])
			i := 2
			limit := 2 + listLen
			if limit > len(d) {
				limit = len(d)
			}
			for i+3 <= limit {
				nt := d[i]
				nl := int(d[i+1])<<8 | int(d[i+2])
				i += 3
				if i+nl > limit {
					break
				}
				if nt == 0 {
					t.sniHs = 4 + p + i
					t.sniLen = nl
					return t, nil
				}
				i += nl
			}
		}
		p += l
	}
	return t, nil
}

// httpHostOffset returns the offset of the hostname in an HTTP/1.x request's
// Host header, or -1. Used for +host split positions.
func httpHostOffset(b []byte) int {
	if !looksHTTP(b) {
		return -1
	}
	lineEnd := bytes.IndexByte(b, '\n')
	for lineEnd >= 0 && lineEnd < len(b) {
		start := lineEnd + 1
		if start >= len(b) {
			break
		}
		next := bytes.IndexByte(b[start:], '\n')
		var line []byte
		if next < 0 {
			line = b[start:]
		} else {
			line = b[start : start+next]
		}
		trimmed := bytes.TrimRight(line, "\r")
		if len(trimmed) == 0 {
			break
		}
		if len(trimmed) > 5 && strings.EqualFold(string(trimmed[:5]), "host:") {
			i := 5
			for i < len(trimmed) && (trimmed[i] == ' ' || trimmed[i] == '\t') {
				i++
			}
			return start + i
		}
		if next < 0 {
			break
		}
		lineEnd = start + next
	}
	return -1
}

func looksHTTP(b []byte) bool {
	for _, m := range []string{"GET ", "POST ", "HEAD ", "PUT ", "DELETE ", "OPTIONS ", "PATCH ", "CONNECT "} {
		if bytes.HasPrefix(b, []byte(m)) {
			return true
		}
	}
	return false
}

// looksTLS reports whether the buffer starts like a TLS handshake record.
func looksTLS(b []byte) bool {
	return len(b) > 0 && b[0] == 0x16
}

func tlsRecordComplete(b []byte) bool {
	if len(b) < 5 || b[0] != 0x16 {
		return false
	}
	recLen := int(b[3])<<8 | int(b[4])
	return len(b) >= 5+recLen
}

// helloReady reports whether enough of the ClientHello has arrived to locate
// the SNI (or the handshake is complete and simply has no SNI).
func helloReady(b []byte) bool {
	info, err := parseHello(b)
	if err != nil {
		return tlsRecordComplete(b)
	}
	return info.sniLen > 0 || info.hsComplete
}

func (s Strategy) String() string {
	return fmt.Sprintf("%s (delay %dms)", s.Raw, s.Delay.Milliseconds())
}
