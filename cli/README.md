# NullDPI CLI

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

NullDPI is a local DPI-bypass proxy (HTTP + SOCKS5) with an optional packet mode.

### Build
```bash
go build -o nulldpi ./cli
```

### Usage
```bash
nulldpi <command> [options]
```

### Commands
- `start` — start the local proxy
- `stop` — stop the running instance
- `restart` — restart with saved configuration
- `status` — show running state and client setup hints
- `test` — test connectivity to blocked sites
- `tune` — try every strategy plus generated custom chains, show which work, and save the best one as the default (`--save=false` to only look)
- `auto` — try strategies and save the first that works
- `learn` — remember the best strategy per site
- `strategies` — list built-in strategies

### Examples
```bash
nulldpi start
nulldpi start --strategy "oob:+sni"
nulldpi test
nulldpi tune
nulldpi auto
sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

### Client setup
```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844
export ALL_PROXY=socks5://127.0.0.1:8845
```
