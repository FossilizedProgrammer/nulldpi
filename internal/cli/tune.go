package cli

import (
	"flag"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// tuneControl is a site that is not filtered in most networks. When it opens
// while the targets do not, the engine and its resolver are fine and the link
// blocks the targets by address — which no handshake shape can change. The
// companion Android app makes the same distinction.
var tuneControl = Target{Name: "example", URL: "https://example.com/", Host: "example.com"}

// tuneOutcome is one strategy after it has been measured against every target.
type tuneOutcome struct {
	strategy string
	reached  int
	total    int
	control  bool
	latency  time.Duration
	perHost  map[string]bool
}

// tuneCandidates is the ordered list the tuner measures: the configured
// strategy first, then every id the picker offers, then any extra strategy the
// user handed in. Duplicates and raw-packet steps without the privileges to run
// them are dropped.
func tuneCandidates(configured, extra string) []string {
	seen := make(map[string]bool)
	var list []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			return
		}
		st, ok := ParseStrategy(raw)
		if !ok || (st.RequiresRoot() && !hasNetRaw()) {
			return
		}
		seen[raw] = true
		list = append(list, raw)
	}
	add(configured)
	for _, c := range strategyChoices() {
		add(c.id)
	}
	for _, raw := range strings.Split(extra, ",") {
		add(raw)
	}
	return list
}

// measureTune starts one temporary proxy for the strategy and asks every target
// for a real page body through it. A separate proxy per candidate is the point:
// the strategy under test is the only thing that changes between rounds.
func measureTune(st Strategy, targets []Target, doh []string, timeout time.Duration) tuneOutcome {
	res := tuneOutcome{strategy: st.Raw, total: len(targets), perHost: make(map[string]bool)}
	resolver := NewResolver(doh, timeout, st)
	p, err := NewProxy("127.0.0.1:0", st, resolver)
	if err != nil {
		return res
	}
	// Learned per-host strategies would mask the candidate's own effect.
	p.useLearned = false
	go func() { _ = p.Serve() }()
	defer p.Close()

	client, err := makeHTTPClient(p.Addr(), timeout)
	if err != nil {
		return res
	}
	for _, t := range targets {
		probe := probeURL(client, t.URL, timeout)
		if probe.OK {
			res.reached++
			res.perHost[t.Name] = true
			res.latency += probe.Latency
		}
	}
	if control := probeURL(client, tuneControl.URL, timeout); control.OK {
		res.control = true
	}
	return res
}

// cmdTune answers "which strategies work on this network?" without leaving a
// proxy behind: every candidate runs on its own ephemeral port for the length
// of one round, exactly like the Android app's tuner.
func cmdTune(args []string) error {
	cfg := loadConfig()
	fs := flag.NewFlagSet("tune", flag.ContinueOnError)
	domains := fs.String("domains", "all", "comma-separated targets, or all")
	timeout := fs.Int("timeout", cfg.TimeoutSec, "per-request timeout in seconds")
	extra := fs.String("strategy", "", "comma-separated strategies to test as well")
	parallel := fs.Int("parallel", 3, "number of strategies measured at once")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *parallel < 1 {
		*parallel = 1
	}

	targets, err := selectTargets(*domains)
	if err != nil {
		return err
	}
	probeTimeout := time.Duration(*timeout) * time.Second
	if probeTimeout > 7*time.Second {
		probeTimeout = 7 * time.Second
	}
	candidates := tuneCandidates(cfg.Strategy, *extra)
	if len(candidates) == 0 {
		return fmt.Errorf("no strategy to test")
	}

	fmt.Fprintf(out, "tuning %d strategies against %d targets (+ control) with a %s timeout ...\n\n",
		len(candidates), len(targets), probeTimeout)
	fmt.Fprintln(out, "each strategy gets a temporary proxy; no daemon is started or stopped")
	fmt.Fprintln(out)

	results := make([]tuneOutcome, len(candidates))
	var mu sync.Mutex
	done := 0
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < *parallel; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				st, ok := ParseStrategy(candidates[idx])
				if !ok {
					continue
				}
				res := measureTune(st, targets, cfg.DoH, probeTimeout)
				results[idx] = res
				mu.Lock()
				done++
				fmt.Fprintf(out, "  [%d/%d] %-36s %d/%d%s\n",
					done, len(candidates), res.strategy, res.reached, res.total, controlMark(res.control))
				mu.Unlock()
			}
		}()
	}
	for i := range candidates {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	sorted := make([]tuneOutcome, 0, len(results))
	for _, r := range results {
		if r.strategy != "" {
			sorted = append(sorted, r)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.reached != b.reached {
			return a.reached > b.reached
		}
		return a.latency < b.latency
	})

	fmt.Fprintln(out)
	header := fmt.Sprintf("%-40s %-7s %-5s %-8s %s", "strategy", "reached", "ctl", "avg", "per target")
	fmt.Fprintln(out, header)
	fmt.Fprintln(out, strings.Repeat("-", len(header)+12))
	for _, r := range sorted {
		avg := "-"
		if r.reached > 0 {
			avg = (r.latency / time.Duration(r.reached)).Round(time.Millisecond).String()
		}
		fmt.Fprintf(out, "%-40s %-7s %-5s %-8s %s\n",
			r.strategy,
			fmt.Sprintf("%d/%d", r.reached, r.total),
			strings.TrimPrefix(controlMark(r.control), " "),
			avg,
			targetMarks(r.perHost, targets))
	}

	controlOpen := false
	for _, r := range sorted {
		if r.control {
			controlOpen = true
			break
		}
	}

	var green []tuneOutcome
	for _, r := range sorted {
		if r.reached > 0 {
			green = append(green, r)
		}
	}

	fmt.Fprintln(out)
	switch {
	case len(green) > 0:
		best := green[0]
		fmt.Fprintf(out, "working:  %d of %d strategies opened at least one target\n", len(green), len(sorted))
		fmt.Fprintf(out, "best:     %s (%d/%d)\n", best.strategy, best.reached, best.total)
		fmt.Fprintf(out, "use it:   nulldpi start --strategy %q\n", best.strategy)
		if best.reached < best.total {
			fmt.Fprintln(out, "          the remaining targets may need a stronger chain or packet mode")
		}
	case controlOpen:
		fmt.Fprintln(out, "result:   nothing opened, but the control site did.")
		fmt.Fprintln(out, "          The link blocks the targets by address, not by what the handshake")
		fmt.Fprintln(out, "          says, so no handshake shape will change it. Packet mode")
		fmt.Fprintln(out, "          (--mode packet) or another network is the way forward.")
	default:
		fmt.Fprintln(out, "result:   nothing opened, including the control site.")
		fmt.Fprintln(out, "          Check the connection and the DoH endpoints (--doh) first; the")
		fmt.Fprintln(out, "          engine itself may be unable to resolve anything here.")
	}
	return nil
}

func controlMark(ok bool) string {
	if ok {
		return " ok"
	}
	return " no"
}

func targetMarks(perHost map[string]bool, targets []Target) string {
	parts := make([]string, 0, len(targets))
	for _, t := range targets {
		mark := "--"
		if perHost[t.Name] {
			mark = "ok"
		}
		parts = append(parts, shortName(t.Name)+":"+mark)
	}
	return strings.Join(parts, " ")
}

func shortName(name string) string {
	if len(name) <= 2 {
		return name
	}
	return name[:2]
}
