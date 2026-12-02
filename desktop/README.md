# NullDPI Desktop

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

Fyne-based desktop GUI for Linux. The core is linked into the app, so the result is one self-contained binary that needs no separate `nulldpi` executable.

### Build desktop
```bash
go build -o nulldpi-desktop ./desktop
```

### Features
- Start / Stop / Restart / Status / Test
- Tune: measures every strategy and a set of generated custom chains against
  the same targets the Android app uses, shows which of them work, and saves the
  best one as the strategy the next Start uses; a control site tells a filtered
  site from a broken engine
- The log pane keeps itself scrolled to the newest line as output arrives
- Strategy picker with curated list and custom input
- Streaming command output
- 5 languages: English, Persian, Russian, Spanish, Chinese

### Release build
Use `./build-release.sh` to build all release artifacts; `./build-desktop.sh`
builds the Linux binary on its own. Fyne needs cgo and the X11/Wayland
development headers, so the build runs on Linux.
