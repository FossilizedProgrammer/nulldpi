# NullDPI

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

A Linux command-line tool that tries to bypass DPI filtering with a **local proxy that
does not require root**, and, when needed, enables the advanced **packet-level** mode
using the bundled packet engine.

Main goal: bypass filtering over your own direct connection, without relays and without
a VPN. Phase one focuses on Linux and the CLI.

---

## 1) Architecture

```
                        Default mode (no root)
┌──────────┐  HTTP CONNECT  or  ┌──────────────────────────────┐
│ browser/ │  SOCKS5 CONNECT   │      NullDPI (local proxy)   │
│   app    │ ───────────────►  │  ┌────────────────────────┐  │
└──────────┘                   │  │ DoH resolver           │  │
                               │  ├────────────────────────┤  │
                               │  │ desync engine:         │  │
                               │  │  tlsrec / split /      │  │
                               │  │  disorder / oob /      │  │
                               │  │  chunk / tlsminor      │  │
                               │  └────────────────────────┘  │
                               └───────────────┬──────────────┘
                                               │ direct TCP
                                               ▼
                                         Internet / server

                        Advanced mode (requires root)
┌──────────┐    nftables     ┌──────────────┐   NFQUEUE 200   ┌─────────────┐
│  system  │ ──────────────► │ packet engine│ ◄────────────── │  recipes    │
└──────────┘   (kernel)      │  + Lua       │                 │             │
                               └──────────────┘                 └─────────────┘
```

### Why two modes?

- The packet mode takes packets from the kernel through **NFQUEUE** and needs **root**
  to manipulate packets (fake, TTL changes, checksum rewrites, ...). Its engine lives in
  `upstream/` and is separate from the proxy.
- For the primary goal (no root) a local proxy is implemented that applies effective
  TCP-layer techniques in user space:
  - **tlsrec**: split the ClientHello into two TLS records (TLS-standard compliant, but
    in some networks it only passes the handshake and stalls after ~64KB)
  - **split / sni-split**: split at an arbitrary offset or inside the SNI, with multiple
    cut points
  - **disorder**: send the first piece with `TTL=1` so only the DPI sees it and the
    server receives it later (via retransmit)
  - **oob**: send one urgent byte with `MSG_OOB` at the split boundary
  - **chunk**: split into equal-sized pieces
  - **tlsminor**: change the TLS record minor version
  - **dcsmix**: change the case of the Host header in plain HTTP
  - **fake** (root/CAP_NET_RAW only): send a decoy ClientHello with a random seq and
    low TTL before the real data; the DPI sees it and the server discards it
- Two listeners start at the same time and both use the same desync engine:
  **HTTP proxy** (default `127.0.0.1:8844`) and **SOCKS5** (default `127.0.0.1:8845`).
  SOCKS5 supports only `CONNECT`, only on loopback, optionally with username/password
  (`--socks-auth user:pass`).
- DNS was also poisoned in this environment; the proxy resolves domain names itself
  through **DNS-over-HTTPS** (default `1.1.1.1`), caches the result and rejects fake
  responses (bogon, loopback, block page addresses, etc.).
- A successful strategy is learned per domain (`learn`) and applied automatically next
  time for that domain, even if the global strategy is `none`.

---

## 2) Build

Prerequisite: Go 1.22 or newer.

```bash
go build -o nulldpi ./cli
go build -o nulldpi-desktop ./desktop
```

The packet-mode engine source is in `upstream/` (cloned) and is not needed for proxy
mode.

Full multilingual guides (Persian, English, Russian, Spanish, Chinese) are available
in `cli/README.md` and `desktop/README.md`.

---

## 3) Commands

```bash
./nulldpi start                 # local proxy: HTTP on 8844, SOCKS5 on 8845
./nulldpi status                # state + client setup hints
./nulldpi test                  # test YouTube/Facebook/WhatsApp/Telegram
./nulldpi test --domains all    # test all targets (including Instagram and X)
./nulldpi tune                  # try every strategy and show which work here
./nulldpi auto                  # per-host learning, global strategy set to none
./nulldpi learn                 # learn a separate strategy per site
./nulldpi learn --reset         # clear per-host memory
./nulldpi restart               # restart with saved settings
./nulldpi stop
./nulldpi strategies            # list strategies

# Advanced packet mode (root):
./nulldpi start --mode packet --dry-run   # only show nft/engine commands
sudo ./nulldpi start --mode packet
sudo ./nulldpi stop
```

Common options:

| Option | Description |
|---|---|
| `--port N` | HTTP proxy port (default 8844) |
| `--socks-port N` | SOCKS5 proxy port (default 8845) |
| `--socks-auth U:P` | enable SOCKS5 username/password |
| `--http-mod M` | plain-HTTP tweak; currently `dcsmix` |
| `--fake-ttl N` | fake packet TTL (default 4, root only) |
| `--fake-md5` | add TCP MD5 signature to fake packet (root only) |
| `--fake-sni NAME` | SNI used inside fake packet (root only) |
| `--strategy S` | strategy name, e.g. `oob:+sni` or `split:10` (default `none`) |
| `--mode proxy\|packet` | run mode |
| `--doh URLS` | comma-separated DoH endpoints |
| `--timeout SEC` | per-request timeout |
| `--domains LIST` | `default`, `all`, or a list of names |

Settings are stored in `~/.config/nulldpi/config.json` and PID/logs in
`~/.local/state/nulldpi/`.

---

## 4) Strategies

The split position can be an absolute number or an anchor: `sni`, `sni_mid`,
`sni_end`, `host`, `mid`, `end`, `null`, with an offset like `3+sni` or
`-1+sni_end`. Multiple positions are comma-separated (`split:1,3,7`) and steps
are chained with `/`.

| Strategy | What it does |
|---|---|
| `tlsrec:<pos>[:delay]` | splits the ClientHello into two TLS records, cut at `pos` (default SNI middle) |
| `sni-split[:delay]` | splits inside the SNI name into two TCP segments |
| `split:<pos>[:delay]` | splits at an arbitrary offset/anchor (multiple points with commas) |
| `disorder:<pos>[:delay]` | first piece goes with `TTL=1` and arrives after retransmit; DPI loses the order |
| `oob:<pos>[:delay]` | one urgent byte with `MSG_OOB` at the split boundary |
| `chunk:<size>[:delay]` | splits into equal-sized pieces |
| `tlsminor:<ver>` | rewrites the TLS record minor version |
| `first-byte` | splits after the first byte |
| `fake[:delay]` | sends a decoy ClientHello before real data; **root or CAP_NET_RAW only** |
| `none` | only DoH is active, no manipulation |

Default is `none`; the best approach is to run `learn` so a suitable strategy is
found and stored per domain. Chained examples:

```bash
./nulldpi learn
./nulldpi start
./nulldpi start --strategy "oob:+sni"
./nulldpi start --strategy "oob:+sni/chunk:5"
./nulldpi start --strategy "split:1,3"
```

The default delay between pieces is 10 ms so the kernel does not re-merge them.
If a page stalls after a few tens of KB, drop `tlsrec` and try `oob:+sni`.

### Privilege levels

NullDPI detects the privilege level at runtime and enables features accordingly:

| Access | Features |
|---|---|
| root or `CAP_NET_RAW` | all strategies, including `fake` with `--fake-ttl`/`--fake-md5`/`--fake-sni`, and `--mode packet` |
| no root | only userspace strategies: `tlsrec`, `split`, `disorder`, `oob`, `chunk`, `tlsminor`, `first-byte`, `dcsmix` |

- If `fake` is selected without enough privileges, the program stops **before starting**
  with a clear error.
- `auto` and `learn` add `fake` candidates only when enough privileges exist, so no
  test fails pointlessly on a normal run.
- A learned strategy that needs root is ignored when running without root.
- `status` shows the `privileges:` line so you know which features are active.

`tune` answers the other question: which strategies work on this network at all.
Every picker strategy, a set of generated chains the picker does not ship (e.g.
`oob:+sni/tlsrec:+sni`; they show up as `custom` in the table), the configured
strategy and anything passed with `--strategy` gets its own temporary proxy and
is asked for a real page body from each target, in parallel, and the table at the
end marks the ones that opened something. It also asks `example.com` as a
control: if the control opens and the targets do not, the link blocks their
addresses and no handshake shape will help (`--mode packet` or another network is
the way forward). The best result is saved as the default strategy, so the next
`start` (or the desktop app's Start button) uses it — pass `--save=false` to only
look. The desktop app has the same run behind its **Tune** button and shows the
saved winner in its picker; the Android app runs the same chains in its tuner and
saves the best one it finds.

`learn` tests each domain separately and stores the first strategy that returns the
**real page body** in `~/.local/state/nulldpi/learned.json`; the proxy checks that
domain's memory first on CONNECT, then the global strategy. `auto` does exactly the
same and finally sets the global strategy to `none`, because tricks are only needed
for filtered sites and applying them to other domains can slow down or stall
traffic. `auto`/`learn`/`test` ignore per-host memory while evaluating candidates
so the result is real.

---

## 5) Real test results in this environment

Test environment: Linux, non-root user, system DNS returns the fake address
`10.10.34.36` for filtered domains. All tests were **direct TCP connections**
from inside the proxy, without any external proxy.

| Site | Direct (system DNS) | Through proxy | Learned strategy |
|---|---|---|---|
| YouTube | fail | 200 (full page) | `oob:+sni` |
| Facebook | fail | 200 (full page) | `oob:+sni` |
| WhatsApp Web | fail | 200 (full page) | `oob:+sni` |
| Reddit | — | — | not tested |
| Instagram | — | — | not tested |

Notes:

- The "direct" failure is mainly due to **poisoned DNS**; after DoH, filtered sites
  also face **RST after ClientHello** (SNI-DPI).
- Previously `tlsrec` returned HTTP 200 but the DPI silently killed the connection
  after about 64KB; the browser stayed in "transferring data" forever. Now `test`
  actually reads the page body (32KB) and reports this as `stalled`.
- `oob:+sni` sends one urgent byte between two segments: the TLS stream stays
  intact, but the DPI cannot reconstruct the ClientHello. In this network the whole
  page downloads with this strategy.
- On unfiltered domains (e.g. Cloudflare) the `none` strategy is applied; `oob`
  there can cause stalls, which is why the global strategy is `none` and tricks go
  only per-host.
- Reddit replaced Telegram in the default list and has not been tested on this
  network yet; run `nulldpi test --domains reddit` for a real result.
- Results depend on your network; always run `auto` and `test` on your own network.

---

## 6) Client setup

```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844

# or for applications that want SOCKS5:
export ALL_PROXY=socks5://127.0.0.1:8845
```

For a browser or app, set the HTTP proxy manually to `127.0.0.1:8844` or the
SOCKS5 proxy to `127.0.0.1:8845`. Both share one engine and one strategy.

On Windows `nulldpi start` also switches the **system proxy** (the WinINet
setting Chrome, Edge, Firefox and friends read) to `127.0.0.1:8844`, so browsers
work right after Start without any manual setup. Without it the browser resolves
hostnames with the system DNS on its own, gets the filtered answers and fails
even though `nulldpi test` shows every site reachable. Loopback and private
ranges are bypassed, a PAC script is temporarily disabled, and the previous
settings are written back on `nulldpi stop` (also for a stale switch left by a
crashed run). Opt out with `--sysproxy=false`.

Example with curl (you can also enable the decoy as root):

```bash
sudo ./nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

```bash
curl --socks5-hostname 127.0.0.1:8845 https://www.youtube.com/
```

SOCKS5 currently supports only `CONNECT` (TCP): loopback only, optionally with
username/password (RFC 1929), and no `UDP ASSOCIATE` (so UDP/QUIC does not pass).

With authentication:

```bash
./nulldpi start --socks-auth me:secret
curl --socks5-hostname me:secret@127.0.0.1:8845 https://www.youtube.com/
```

If the browser uses QUIC, UDP traffic does not go through the proxy; disable QUIC
in the browser if you have problems.

---

## 7) Packet mode (optional, root)

Prerequisites:

- Build the packet engine:
  ```bash
  cd upstream
  make -C nfq2            # produces an executable in nfq2/
  ```
  Required packages:
  - Debian/Ubuntu: `build-essential zlib1g-dev libnetfilter-queue-dev libmnl-dev libluajit-5.1-dev`
  - Fedora: `gcc make zlib-devel libnetfilter-queue-devel libmnl-devel luajit-devel`
- `nftables` and a kernel with NFQUEUE.
- root.

NullDPI finds the engine automatically inside `upstream/nfq2/`. If it is elsewhere:

```bash
export NULLDPI_ENGINE=/path/to/engine
```

Lua scripts are also picked automatically from `upstream/lua/`. To set them manually:

```bash
export NULLDPI_LUA_INIT=/path/to/core.lua,/path/to/rules.lua
```

Then:

```bash
sudo ./nulldpi start --mode packet
```

This creates an nftables table named `inet nulldpi` and sends the first packets of
TCP 80/443 and UDP 443 to queue 200, then runs the engine with its sample command
(`fake` + `multisplit`). `stop` removes both the process and the nft rules.

To see the exact commands without running them:

```bash
./nulldpi start --mode packet --dry-run
```

To find a strategy in packet mode, use the search tool bundled with the engine in
`upstream/` (requires root).

Packet mode was not tested in this environment (no root and no NFQUEUE libraries).

---

## 8) Limitations

- IP-level blocks (like Telegram in this test) are not solved by the local proxy.
- The proxy covers TCP (HTTP CONNECT and SOCKS5 CONNECT); UDP/QUIC and proprietary
  protocols (e.g. MTProto) are not covered.
- `fake` needs a raw socket (root or `CAP_NET_RAW`) and currently works only for
  IPv4 destinations; the decoy packet intentionally has no ACK flag so the server
  silently discards it and the real connection is not harmed.
- `seqovl` and `udp-fake` are not yet in the proxy engine; their equivalents are
  available in `--mode packet`.
- `disorder` adds a short RTO to the connection (retransmit) and may fail on
  servers that do not tolerate reordering; `oob:+sni` is a faster and safer option.
- `tlsrec` in some networks only passes the handshake and then stalls the
  connection; if a page stays half-loaded, switch to `oob:+sni`.
- If the DoH endpoint is blocked, provide another one with `--doh`.
- The fake-response filter also rejects private/loopback addresses, so internal
  network names (like `nas.local`) are not resolved through the proxy. There is an
  exception for `localhost`; use a direct IP for the rest.
- User-facing utilities (systemd service, PAC, GUI) are not in phase one.
- On Windows the code compiles and the proxy works, but `oob` (urgent data) and
  `fake` (raw socket) are unavailable and packet mode is Linux-only. An `oob`
  step falls back to a split with a 12 ms gap between the pieces — the same
  segment boundary, without the urgent byte — and the desktop starts with
  `tlsrec:-1+sni_end` there, since that needs nothing from the socket.
- The Windows desktop executable is built as a GUI-subsystem program
  (`-H windowsgui`), so double-clicking it opens only the window, with no console
  window behind it. Use `nulldpi-windows-amd64.exe` from `./cli` when you want a
  terminal.

---

## 12) Automated builds and releases

The `.github/workflows/build.yml` workflow runs the tests (`gofmt`, `go vet`,
`go test`) on every push and PR and builds binaries for four targets:

- `nulldpi-linux-amd64`
- `nulldpi-linux-arm64`
- `nulldpi-windows-amd64.exe`
- `nulldpi-darwin-arm64`

Pushing a version tag automatically attaches the same binaries to a GitHub release:

```bash
git tag v0.4.0
git push origin v0.4.0
```

No compiled file is kept in the repository; `.gitignore` ignores binaries, the
`dist/` folder, `.freebuff/` and prebuilt libraries.

---

## 9) Project structure

```
cli/           command-line code (Go)
desktop/       desktop application (Fyne)
main.go        CLI and help
config.go      settings and XDG paths
daemon.go      start/stop/status/restart/serve
proxy.go       local HTTP/CONNECT proxy
socks.go       SOCKS5 listener (CONNECT + auth) with the same desync engine
desync.go      multi-record ClientHello parsing and strategy engine
doh.go         DNS-over-HTTPS + cache + rejection of fake responses
learn.go       per-host strategy memory and the learn command
probe.go       test and auto
packet.go      packet-level mode + nftables
rawfake.go     decoy packet construction (decoy, TTL, md5, SNI)
platform_unix.go   raw socket, TTL and OOB for Linux/BSD/macOS
platform_windows.go Windows version (no OOB and no raw packet)
rawfake_test.go tests for packet/decoy construction and access gating
probe_test.go  tests for stall detection in test/learn
desync_test.go tests for the strategy engine and DNS filtering
.github/workflows/build.yml automated Linux/Windows/macOS builds + release
upstream/      packet engine source (for packet mode)
```

---

## 10) Suggested next steps (phase two)

1. Upstream SOCKS5/HTTP support for bypassing IP-level blocks.
2. UDP/QUIC coverage (SOCKS5 `UDP ASSOCIATE`) or automatic browser redirection to TCP.
3. Per-user systemd service and PAC for automatic client configuration.
4. Automated testing of packet mode with the engine search tool and mapping results to CLI strategies.
5. Detection of mid-connection drops and automatic strategy upgrade for that domain.
6. IPv6 coverage for the decoy packet and adding `seqovl` to the proxy engine.

---

## 11) Techniques and rationale

All methods in this project use well-known, public DPI-bypass techniques applied in
user space:

| Technique | Why it is effective |
|---|---|
| ClientHello split at SNI | simple filters only see the packet containing the full name |
| TLS record reframing (`tlsrec`) | filters that reassemble TCP but read one record get confused |
| Reordering with `TTL=1` (`disorder`) | DPI sees the order, server reassembles correctly after retransmit |
| Urgent byte (`oob`) | the filter's counter/parser breaks on out-of-band data |
| Multiple splits and `chunk` | extra boundaries for reassembly and pattern matching |
| `tlsminor` | some filters are sensitive to the record version |
| `dcsmix` | filters that match Host letter by letter |
| DoH + rejection of fake responses | poisoned DNS and block pages are removed |
| Per-host memory | each site reopens with the technique that actually worked for it |

### What was deliberately not implemented

- **seqovl and fake over UDP**: need NFQUEUE/raw socket with full flow control; their
  equivalents are available in `--mode packet`. (`fake` based on raw socket was
  implemented.)
- **`UDP ASSOCIATE`/udp-fake**: the current desync engine is TCP; QUIC is not yet
  covered (see limitations).
- **Kernel driver/service**: OS-specific and impossible without root; their TCP
  equivalents (`split`, `disorder`, SNI-based splitting) were implemented.
- **Real `random` splitting**: non-reproducible and has no fixed place in automated
  search; the same effect can be obtained with `split:<number>`.
```
