package cli

import (
	"testing"
	"time"
)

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

// A stopped run must stop dialing: the desktop Stop button relies on this to
// end a long list instead of waiting for every remaining candidate.
func TestCancelTuneSkipsMeasurements(t *testing.T) {
	st, ok := ParseStrategy("none")
	if !ok {
		t.Fatal("none does not parse")
	}
	targets := []Target{{Name: "example", URL: "https://example.com/", Host: "example.com"}}
	CancelTune()
	t.Cleanup(func() { tuneStop.Store(false) })
	done := make(chan tuneOutcome, 1)
	go func() { done <- measureTune(st, targets, nil, 5*time.Second) }()
	select {
	case res := <-done:
		if res.reached != 0 {
			t.Fatalf("cancelled run still reached %d targets", res.reached)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("measureTune kept probing after CancelTune")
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
