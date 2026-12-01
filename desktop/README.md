# NullDPI Desktop

**English** · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

Fyne-based desktop GUI for Windows and Linux. The core is linked into the app, so the result is one self-contained binary that needs no separate `nulldpi` executable.

### Build desktop
```bash
go build -o nulldpi-desktop ./desktop
```

### Features
- Start / Stop / Restart / Status / Test
- Strategy picker with curated list and custom input
- Streaming command output
- 5 languages: English, Persian, Russian, Spanish, Chinese

### Release build
Use `./build-release.sh` to build all release artifacts.
