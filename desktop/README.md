# NullDPI Desktop

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

Fyne-based desktop GUI for Windows and Linux. The core is linked into the app, so the result is one self-contained binary that needs no separate `nulldpi` executable.

### Build desktop
```bash
go build -o nulldpi-desktop ./desktop
```

### Features
- Start / Stop / Restart / Status / Test
- Tune: measures every strategy against the same targets the Android app uses
  and shows which of them work on the current network, with a control site to
  tell a filtered site from a broken engine
- Strategy picker with curated list and custom input
- Streaming command output
- 5 languages: English, Persian, Russian, Spanish, Chinese

### Release build
Use `./build-release.sh` to build all release artifacts.

The Windows build uses `-H windowsgui`, so the executable opens its window with
no terminal behind it. Run `nulldpi-windows-amd64.exe` (CLI) for terminal use.
