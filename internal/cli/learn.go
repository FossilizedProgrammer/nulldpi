package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// StrategyMemory remembers which strategy worked for a given host, so a site
// that needed a stronger technique keeps it. It is stored next to the pid file
// and applied automatically by both the HTTP and SOCKS5 front-ends.
type StrategyMemory struct {
	mu sync.Mutex
	m  map[string]string
}

var (
	memoryOnce sync.Once
	memoryInst *StrategyMemory
)

func defaultMemory() *StrategyMemory {
	memoryOnce.Do(func() { memoryInst = loadMemory() })
	return memoryInst
}

func loadMemory() *StrategyMemory {
	m := &StrategyMemory{m: make(map[string]string)}
	path, err := stateFile("learned.json")
	if err != nil {
		return m
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(data, &m.m)
	return m
}

func (m *StrategyMemory) lookup(host string) (string, bool) {
	host = normalizeHost(host)
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.m[host]
	return raw, ok
}

func (m *StrategyMemory) set(host, raw string) error {
	host = normalizeHost(host)
	m.mu.Lock()
	m.m[host] = raw
	snapshot := make(map[string]string, len(m.m))
	for k, v := range m.m {
		snapshot[k] = v
	}
	m.mu.Unlock()

	path, err := stateFile("learned.json")
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func (m *StrategyMemory) forget() error {
	m.mu.Lock()
	m.m = make(map[string]string)
	m.mu.Unlock()
	path, err := stateFile("learned.json")
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func (m *StrategyMemory) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.m)
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}

// ForHost returns the learned strategy for target when one is recorded.
func (s Strategy) ForHost(target string) Strategy {
	raw, ok := defaultMemory().lookup(target)
	if !ok {
		return s
	}
	learned, valid := ParseStrategy(raw)
	if !valid || (learned.RequiresRoot() && !hasNetRaw()) {
		return s
	}
	dbg("using learned strategy %q for %s", raw, target)
	return learned
}

// strategyCandidates is the probe ladder, ordered simplest/most compatible
// first. It mixes our own transforms with the userspace tricks that work on
// real filters: tlsrec with different cut points, split/disorder/oob on SNI and
// Host, chunked splits and TLS minor-version tweaks.
func strategyCandidates() []string {
	// Cheap, non-invasive transforms first: most hosts need nothing at all, and
	// a filtered host fails a plain split in a few hundred milliseconds. TLS
	// record re-framing (tlsrec) comes last: some filters let its handshake
	// through and then silently freeze the flow after the first burst, which is
	// worse than an immediate reset.
	c := []string{
		"none",
		"split:1",
		"split:+sni",
		"split:10",
		"sni-split",
		"chunk:5",
		"disorder:+sni",
		"oob:+sni",
		"oob",
		"oob:5",
		"first-byte",
		"split:+host",
		"tlsminor:1/split:+sni",
	}
	// Raw-packet decoys need CAP_NET_RAW; only offer them when we have it.
	if hasNetRaw() {
		c = append(c,
			"fake",
			"fake/oob:+sni",
			"fake/split:+sni",
		)
	}
	return append(c,
		"chunk:10",
		"split:1,3,7",
		"split:5",
		"sni-split:30",
		"oob:+sni:200",
		"oob:+sni:500",
		"tlsrec",
		"tlsrec:-1+sni_end",
		"tlsrec:+sni",
		"tlsrec:sni_mid:30",
	)
}

// cmdLearn probes each target and remembers the first strategy that works for
// that host, so a site that needs a stronger technique keeps it afterwards.
func cmdLearn(args []string) error {
	cfg := loadConfig()
	fs := flag.NewFlagSet("learn", flag.ContinueOnError)
	domains := fs.String("domains", "default", "comma-separated targets, or all")
	timeout := fs.Int("timeout", cfg.TimeoutSec, "per-request timeout in seconds")
	reset := fs.Bool("reset", false, "forget every learned strategy")
	if err := fs.Parse(args); err != nil {
		return err
	}

	mem := defaultMemory()
	if *reset {
		if err := mem.forget(); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Fprintln(out, "learned strategies cleared")
		return nil
	}

	targets, err := selectTargets(*domains)
	if err != nil {
		return err
	}
	probeTimeout := time.Duration(*timeout) * time.Second
	if probeTimeout > 5*time.Second {
		probeTimeout = 5 * time.Second
	}
	if err := learnTargets(cfg, targets, probeTimeout); err != nil {
		return err
	}

	if pid, running := isAlive(); running {
		fmt.Fprintf(out, "restart the running proxy to apply: nulldpi restart (pid %d)\n", pid)
	} else {
		fmt.Fprintln(out, "saved. start it with: nulldpi start")
	}
	return nil
}

// learnTargets probes every candidate for every target and remembers the first
// one that delivers a real page body, not just a status line.
func learnTargets(cfg Config, targets []Target, timeout time.Duration) error {
	resolver := NewResolver(cfg.DoH, timeout, Strategy{})
	mem := defaultMemory()
	candidates := strategyCandidates()

	fmt.Fprintf(out, "learning a strategy per host (%d candidates, %d targets) ...\n\n", len(candidates), len(targets))
	fmt.Fprintf(out, "%-14s %-30s %s\n", "target", "strategy", "status")
	fmt.Fprintln(out, strings.Repeat("-", 64))

	failed := 0
	for _, t := range targets {
		found := ""
		lastErr := ""
		for _, cand := range candidates {
			st, ok := ParseStrategy(cand)
			if !ok {
				continue
			}
			p, err := NewProxy("127.0.0.1:0", st, resolver)
			if err != nil {
				return err
			}
			p.useLearned = false
			go p.Serve()
			client, err := makeHTTPClient(p.Addr(), timeout)
			if err != nil {
				p.Close()
				return err
			}
			res := probeURL(client, t.URL, timeout)
			p.Close()
			if res.OK {
				found = cand
				break
			}
			lastErr = res.Err
		}
		if found == "" {
			failed++
			status := "failed"
			if lastErr != "" {
				status = "failed (" + shortErrText(lastErr) + ")"
			}
			fmt.Fprintf(out, "%-14s %-30s %s\n", t.Name, "-", status)
			continue
		}
		if err := mem.set(t.Host, found); err != nil {
			return err
		}
		fmt.Fprintf(out, "%-14s %-30s %s\n", t.Name, found, "learned")
	}

	fmt.Fprintln(out)
	if failed > 0 {
		fmt.Fprintf(out, "%d target(s) could not be reached with any userspace strategy;\n", failed)
		fmt.Fprintln(out, "that block is likely at IP level. Packet mode (--mode packet) may help.")
	}
	return nil
}

func shortErrText(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 40 {
		s = s[:40] + "..."
	}
	return s
}
