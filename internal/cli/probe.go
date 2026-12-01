package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Target struct {
	Name string
	URL  string
	Host string
}

var allTargets = []Target{
	{Name: "youtube", URL: "https://www.youtube.com/", Host: "www.youtube.com"},
	{Name: "facebook", URL: "https://www.facebook.com/", Host: "www.facebook.com"},
	{Name: "whatsapp", URL: "https://web.whatsapp.com/", Host: "web.whatsapp.com"},
	{Name: "reddit", URL: "https://www.reddit.com/", Host: "www.reddit.com"},
	{Name: "instagram", URL: "https://www.instagram.com/", Host: "www.instagram.com"},
	{Name: "x", URL: "https://x.com/", Host: "x.com"},
}

func selectTargets(list string) ([]Target, error) {
	list = strings.TrimSpace(strings.ToLower(list))
	if list == "" || list == "blocked" || list == "default" {
		return allTargets[:5], nil
	}
	if list == "all" {
		return allTargets, nil
	}
	var out []Target
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		found := false
		for _, t := range allTargets {
			if t.Name == name {
				out = append(out, t)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown target %q (available: youtube, facebook, whatsapp, reddit, instagram, x, all)", name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no targets selected")
	}
	return out, nil
}

type ProbeResult struct {
	OK      bool
	Status  int
	Latency time.Duration
	Err     string
}

func (r ProbeResult) Short() string {
	if !r.OK {
		return "fail"
	}
	return fmt.Sprintf("%d (%dms)", r.Status, r.Latency.Milliseconds())
}

func makeHTTPClient(proxyAddr string, timeout time.Duration) (*http.Client, error) {
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&netDialer).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     true,
	}
	if proxyAddr != "" {
		u, err := parseProxyURL(proxyAddr)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

var netDialer = net.Dialer{Timeout: 10 * time.Second}

// probeURL fetches the page and requires actual body bytes. A status code is
// not enough: a broken tunnel can deliver headers and then freeze silently,
// which is exactly how a browser ends up "transferring data" forever.
func probeURL(client *http.Client, rawURL string, timeout time.Duration) ProbeResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ProbeResult{Err: err.Error()}
	}
	req.Header.Set("User-Agent", "nulldpi/"+version)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")

	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)
	if err != nil {
		return ProbeResult{Err: shortErr(err)}
	}
	defer resp.Body.Close()

	const probeBytes = 32 << 10
	n, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, probeBytes))
	if readErr != nil {
		return ProbeResult{Err: fmt.Sprintf("stalled after %d bytes: %s", n, shortErr(readErr))}
	}
	if resp.StatusCode >= 500 {
		return ProbeResult{Err: fmt.Sprintf("status %d", resp.StatusCode)}
	}
	// 3xx without a body is fine; anything else must deliver bytes.
	if n > 0 || (resp.StatusCode >= 300 && resp.StatusCode < 400) {
		return ProbeResult{OK: true, Status: resp.StatusCode, Latency: latency}
	}
	return ProbeResult{Err: fmt.Sprintf("status %d with an empty body", resp.StatusCode)}
}

func shortErr(err error) string {
	if err == nil {
		return "unknown error"
	}
	s := err.Error()
	if u, ok := err.(*url.Error); ok {
		s = u.Err.Error()
	}
	if len(s) > 70 {
		s = s[:70] + "..."
	}
	return s
}

func cmdTest(args []string) error {
	cfg := loadConfig()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	port := fs.Int("port", cfg.Port, "port of a running proxy (0 = temporary)")
	strategy := fs.String("strategy", "", "test a specific strategy with a temporary proxy")
	domains := fs.String("domains", "default", "comma-separated targets, or all")
	timeout := fs.Int("timeout", cfg.TimeoutSec, "per-request timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return err
	}

	targets, err := selectTargets(*domains)
	if err != nil {
		return err
	}
	var st Strategy
	if *strategy != "" {
		var ok bool
		st, ok = ParseStrategy(*strategy)
		if !ok {
			return fmt.Errorf("unknown strategy %q", *strategy)
		}
		if st.RequiresRoot() && !hasNetRaw() {
			return fmt.Errorf("strategy %q needs root or CAP_NET_RAW; re-run with sudo", *strategy)
		}
	}
	resolver := NewResolver(cfg.DoH, time.Duration(*timeout)*time.Second, st)

	proxyAddr := ""
	var temp *Proxy
	var strat Strategy
	if *strategy != "" || *port == 0 {
		s := *strategy
		if s == "" {
			s = cfg.Strategy
		}
		var ok bool
		strat, ok = ParseStrategy(s)
		if !ok {
			return fmt.Errorf("unknown strategy %q", s)
		}
		temp, err = NewProxy("127.0.0.1:0", strat, resolver)
		if err != nil {
			return err
		}
		temp.useLearned = false
		go temp.Serve()
		defer temp.Close()
		proxyAddr = temp.Addr()
	} else {
		if pid, running := isAlive(); running {
			_ = pid
			proxyAddr = fmt.Sprintf("127.0.0.1:%d", cfg.Port)
		} else {
			// No daemon: fall back to a temporary one with the saved strategy.
			strat, _ = ParseStrategy(cfg.Strategy)
			temp, err = NewProxy("127.0.0.1:0", strat, resolver)
			if err != nil {
				return err
			}
			temp.useLearned = false
			go temp.Serve()
			defer temp.Close()
			proxyAddr = temp.Addr()
		}
		if *strategy == "" {
			strat, _ = ParseStrategy(cfg.Strategy)
		}
	}

	directClient, _ := makeHTTPClient("", time.Duration(*timeout)*time.Second)
	proxiedClient, err := makeHTTPClient(proxyAddr, time.Duration(*timeout)*time.Second)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "proxy:    http://%s\n", proxyAddr)
	fmt.Fprintf(out, "strategy: %s\n", strat.Raw)
	if n := defaultMemory().count(); n > 0 {
		fmt.Fprintf(out, "learned:  %d host(s) (see \"nulldpi learn\")\n", n)
	}
	fmt.Fprintf(out, "DNS:      DoH via %s\n", strings.Join(cfg.DoH, ", "))
	fmt.Fprintln(out)

	header := fmt.Sprintf("%-10s %-24s %-24s %s", "target", "direct (system DNS)", "via proxy", "DNS sys -> DoH")
	fmt.Fprintln(out, header)
	fmt.Fprintln(out, strings.Repeat("-", len(header)+8))

	okCount := 0
	for _, t := range targets {
		direct := probeURL(directClient, t.URL, time.Duration(*timeout)*time.Second)
		proxied := probeURL(proxiedClient, t.URL, time.Duration(*timeout)*time.Second)
		if proxied.OK {
			okCount++
		}
		fmt.Fprintf(out, "%-10s %-24s %-24s %s\n", t.Name, direct.Short(), proxied.Short(), resolver.ResolveSummary(t.Host))
		if !proxied.OK {
			fmt.Fprintf(out, "           -> %s\n", proxied.Err)
		}
	}

	fmt.Fprintln(out)
	fmt.Fprintf(out, "result:   %d/%d reachable through the proxy\n", okCount, len(targets))
	if okCount < len(targets) {
		fmt.Fprintln(out, "hint:     try another strategy or run \"nulldpi auto\"")
		return fmt.Errorf("%d target(s) failed through the proxy", len(targets)-okCount)
	}
	return nil
}

func cmdAuto(args []string) error {
	cfg := loadConfig()
	fs := flag.NewFlagSet("auto", flag.ContinueOnError)
	domains := fs.String("domains", "default", "comma-separated targets, or all")
	timeout := fs.Int("timeout", cfg.TimeoutSec, "per-request timeout in seconds")
	mode := fs.String("mode", cfg.Mode, "proxy or packet")
	dry := fs.Bool("dry-run", false, "packet mode: only print a hint")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.Mode = *mode
	cfg.TimeoutSec = *timeout
	cfg.normalize()

	if cfg.Mode == modePacket {
		return autoPacket(cfg, *dry)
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

	// Keep the global strategy neutral: it applies to every host, while the
	// learned entries only touch the sites that actually need a trick. A global
	// oob/tlsrec would slow down or freeze hosts that are not filtered at all.
	cfg.Strategy = "none"
	if err := saveConfig(cfg); err != nil {
		return err
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "global strategy set to \"none\"; learned strategies apply per host")

	if pid, running := isAlive(); running {
		fmt.Fprintf(out, "restarting proxy (pid %d) with the new strategy ...\n", pid)
		_ = stopDaemon()
		if err := startDaemon(cfg); err != nil {
			return err
		}
		waitUntilReady(cfg.Port, 5*time.Second)
		printRunning(cfg)
	} else {
		fmt.Fprintln(out, "saved. start it with: nulldpi start")
	}
	return nil
}

func autoPacket(cfg Config, dryRun bool) error {
	fmt.Fprintln(out, "packet mode uses the bundled packet engine and requires root.")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Its own strategy-search tool is inside upstream/; run it as root from the")
	fmt.Fprintln(out, "project directory to find a working recipe, then start with:")
	fmt.Fprintln(out, "  sudo nulldpi start --mode packet")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Note: auto in proxy mode needs no root and is the recommended path.")
	_ = cfg
	_ = dryRun
	return nil
}
