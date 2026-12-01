# NullDPI Desktop

[English](README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · **简体中文**

基于 Fyne 的 Windows/Linux 桌面界面。核心已链接进应用，因此是单个自包含的可执行文件，无需另外的 CLI。

### 构建桌面端
```bash
go build -o nulldpi-desktop ./desktop
```

### 功能
- 启动 / 停止 / 重启 / 状态 / 测试
- 策略选择器（内置列表 + 自定义输入）
- 实时命令输出
- 5 种语言：英语、波斯语、俄语、西班牙语、中文

### 发布构建
使用 `./build-release.sh` 生成所有发布产物。
