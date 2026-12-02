# NullDPI Desktop

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

Fyne-based desktop GUI for Windows and Linux. The core is linked into the app, so the result is one self-contained binary that needs no separate `nulldpi` executable.

### Build desktop
```bash
go build -o nulldpi-desktop ./desktop
```

### Features
- Start / Stop / Restart / Status / Test
- On Windows, Start also points the system proxy at the local listener and Stop
  puts the previous browser proxy settings back, so the browser needs no manual
  configuration
- Tune: measures every strategy and a set of generated custom chains against
  the same targets the Android app uses, shows which of them work, and saves the
  best one as the strategy the next Start uses; a control site tells a filtered
  site from a broken engine
- The log pane keeps itself scrolled to the newest line as output arrives
- Strategy picker with curated list and custom input
- Streaming command output
- 5 languages: English, Persian, Russian, Spanish, Chinese

### Release build
Use `./build-release.sh` to build all release artifacts.

The Windows build uses `-H windowsgui`, so the executable opens its window with
no terminal behind it. Run `nulldpi-windows-amd64.exe` (CLI) for terminal use.
