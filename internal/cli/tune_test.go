package cli

import "testing"

// Every generated chain must be a strategy the engine actually accepts; a typo
// here would be dropped silently at tune time instead of failing a test.
func TestCustomCandidatesParse(t *testing.T) {
	for _, raw := range customCandidates() {
		st, ok := ParseStrategy(raw)
		if !ok {
			t.Errorf("custom candidate %q does not parse", raw)
			continue
		}
		if st.RequiresRoot() {
			t.Errorf("custom candidate %q needs privileges; it would be skipped on a normal run", raw)
		}
		if isBuiltin(raw) {
			t.Errorf("custom candidate %q is already in the picker", raw)
		}
	}
}

func TestTuneCandidatesLeadingConfigured(t *testing.T) {
	list := tuneCandidates("tlsrec:-1+sni_end", "")
	if len(list) < len(strategyChoices()) {
		t.Fatalf("expected the picker plus custom chains, got %d candidates", len(list))
	}
	if list[0] != "tlsrec:-1+sni_end" {
		t.Fatalf("configured strategy should be measured first, got %q", list[0])
	}
	seen := make(map[string]bool, len(list))
	for _, raw := range list {
		if seen[raw] {
			t.Fatalf("candidate %q listed twice", raw)
		}
		seen[raw] = true
	}
}
