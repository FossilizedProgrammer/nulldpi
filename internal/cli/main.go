package cli

import (
	"fmt"
	"io"
	"os"
	"sync"
)

const version = "0.4.0"

// out and errw are the streams the current invocation reports on. Run sets them
// for its duration, so a host that embeds this package (the desktop app) can
// route the command output into its own UI instead of a terminal.
var (
	out  io.Writer = os.Stdout
	errw io.Writer = os.Stderr
)

// runMu serialises invocations: out/errw are process-wide, and two commands
// driving the same proxy state at once would only fight each other.
var runMu sync.Mutex

func usage() {
	fmt.Fprintf(errw, `nulldpi %s - local DPI-bypass proxy for Linux (no root by default)

Usage:
  nulldpi <command> [options]

Commands:
  start      Start the local HTTP + SOCKS5 proxy (default), or with --mode
             packet, the packet engine
  stop       Stop the running instance
  restart    Restart with the saved configuration
  status     Show running state and client setup hints
  test       Test connectivity to blocked sites through the proxy
  tune       Try every strategy on the current network and show which work
  auto       Try strategies and save the first one that works for all targets
  learn      Remember the best strategy per site
  strategies List built-in strategies

Common options:
  --port N         Local HTTP proxy port (default 8844)
  --socks-port N   Local SOCKS5 proxy port (default 8845)
  --socks-auth U:P Require username/password on the SOCKS5 listener
  --http-mod M     Plain-HTTP tweaks: dcsmix
  --fake-ttl N     TTL of the fake packet (root only, default 4)
  --fake-md5       Add the TCP MD5 signature to fake packets (root only)
  --fake-sni NAME  SNI used inside fake packets (root only)
  --strategy S     Strategy name (see "strategies"; default none)
  --mode M         proxy (default, no root) | packet (advanced, root)
  --doh URLS       Comma-separated DoH endpoints
  --timeout SEC    Per-request timeout (default 10)
  --sysproxy       Windows: point the system (browser) proxy at nulldpi on
                   start and put it back on stop. Default true; disable with
                   --sysproxy=false
  --dry-run        packet mode: print the nft/engine commands only

Examples:
  nulldpi start
  nulldpi test
  nulldpi tune
  nulldpi auto
  nulldpi test --domains all
  nulldpi learn --domains all
  nulldpi start --socks-auth me:secret
  nulldpi start --strategy "tlsrec:-1+sni_end/disorder:+sni"
  sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
  nulldpi start --mode packet --dry-run
  nulldpi start --mode packet     # requires root

Client setup (per application, or shell-wide):
  export https_proxy=http://127.0.0.1:8844
  export http_proxy=http://127.0.0.1:8844
  export ALL_PROXY=socks5://127.0.0.1:8845

Both listeners share the same userspace desync engine and need no root.
`, version)
}

// Run executes one nulldpi invocation; args excludes the program name. It
// returns the process exit code: 0 success, 1 command error, 2 usage error.
// It never exits the process, so a GUI can run commands in-process.
func Run(args []string, stdout, stderr io.Writer) int {
	runMu.Lock()
	defer runMu.Unlock()
	if stdout != nil {
		out = stdout
	}
	if stderr != nil {
		errw = stderr
	}
	if len(args) == 0 {
		usage()
		return 2
	}

	var err error
	rest := args[1:]
	switch args[0] {
	case "start":
		err = cmdStart(rest)
	case "stop":
		err = cmdStop(rest)
	case "restart":
		err = cmdRestart(rest)
	case "status":
		err = cmdStatus(rest)
	case "test":
		err = cmdTest(rest)
	case "tune":
		err = cmdTune(rest)
	case "auto":
		err = cmdAuto(rest)
	case "learn":
		err = cmdLearn(rest)
	case "strategies":
		printStrategies()
	case "serve":
		// internal: detached proxy process
		err = cmdServe(rest)
	case "version", "--version", "-v":
		fmt.Fprintln(out, version)
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		return 2
	}

	if err != nil {
		fmt.Fprintln(errw, "error:", err)
		return 1
	}
	return 0
}

type strategyChoice struct {
	id    string
	label string
}

// strategyChoices mirrors the curated picker in the companion Android app
// (NullDpiStrategies.choices): a fixed, human-labelled set of strategies a
// user can hand to --strategy verbatim, ordered with the recommended default
// first. Raw-packet (fake) variants are only offered when we have the
// privileges to run them.
func strategyChoices() []strategyChoice {
	base := []strategyChoice{
		{"oob:+sni", "OOB at the SNI"},
		{"oob:+sni_end", "OOB at the end of the SNI"},
		{"split:+sni", "Split at the SNI"},
		{"split:+sni_end", "Split at the end of the SNI"},
		{"split:1", "One-byte split"},
		{"first-byte", "Split after the first byte"},
		{"sni-split", "SNI split"},
		{"disorder", "Disorder"},
		{"disorder:+sni", "Disorder at the SNI"},
		{"tlsrec:+sni", "TLS record split"},
		{"tlsrec:-1+sni_end", "TLS record split at the SNI end"},
		{"tlsrec:-1+sni_end/disorder:+sni", "Record split + disorder"},
		{"chunk:1", "One-byte chunks"},
		{"chunk:100", "100-byte chunks"},
		{"tlsminor:1", "TLS 1.0 record version"},
		{"none", "No desync"},
	}
	if hasNetRaw() {
		raw := []strategyChoice{
			{"fake", "Decoy ClientHello (raw packet)"},
			{"fake/oob:+sni", "Decoy + OOB at the SNI"},
			{"fake/split:+sni", "Decoy + split at the SNI"},
		}
		base = append(raw, base...)
	}
	return base
}

func printStrategies() {
	fmt.Fprintln(out, "Selectable strategies (pass any id to --strategy):")
	fmt.Fprintln(out)
	for _, c := range strategyChoices() {
		fmt.Fprintf(out, "  %-40s %s\n", c.id, c.label)
	}
	fmt.Fprintln(out)
	if hasNetRaw() {
		fmt.Fprintln(out, "  (raw-packet variants are listed because root/CAP_NET_RAW is available)")
	} else {
		fmt.Fprintln(out, "  (raw-packet variants are hidden: no root/CAP_NET_RAW)")
	}
	fmt.Fprintln(out)
	fmt.Fprint(out, `Built-in transforms and custom syntax:

  sni-split[:delay_ms]   Split the ClientHello in the middle of the SNI.
  split:<pos>[:delay]    Split at a position: an absolute byte offset, or an
                         anchor such as +sni, +sni_end, +host, +mid, +end,
                         optionally offset (e.g. 3+sni, -1+sni_end).
                         Comma-separated positions split several times.
  tlsrec:<pos>[:delay]   Re-frame the ClientHello as two TLS records, cut at
                         pos (default sni middle).
  disorder:<pos>[:delay] Send the first piece with TTL=1 so only the DPI
                         sees it; the kernel retransmits it after the rest.
  oob:<pos>[:delay]      Send one urgent byte at the split with MSG_OOB.
  chunk:<size>[:delay]   Split the payload into fixed-size segments.
  fake[:delay]           Send a decoy ClientHello first (raw packet, root or
                         CAP_NET_RAW only). Combine with other steps.
  tlsminor:<ver>         Rewrite the TLS record minor version.
  first-byte             Split after the first byte.
  none                   No desync (only the DoH resolver is active)

  Steps chain with "/", e.g. "tlsrec:-1+sni_end/disorder:+sni".

Notes:
  * Every strategy except "fake" runs in user space with no privileges.
  * "fake" builds a decoy on a raw socket and is enabled automatically when
    the process runs as root or has CAP_NET_RAW; otherwise it is refused
    before the proxy starts (and auto/learn skip it).
  * Learned per-host strategies are applied automatically (see "learn").
  * --fake-ttl / --fake-md5 / --fake-sni tune the decoy (root only).
`)
}
