# NullDPI CLI

[English](README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · **简体中文**

NullDPI 是用于绕过 DPI 的本地代理（HTTP + SOCKS5），支持可选的数据包模式。

### 构建
```bash
go build -o nulldpi ./cli
```

### 用法
```bash
nulldpi <command> [options]
```

### 命令
- `start` — 启动本地代理
- `stop` — 停止运行中的实例
- `restart` — 使用已保存配置重启
- `status` — 显示运行状态和客户端设置提示
- `test` — 测试被封锁站点的连通性
- `auto` — 尝试策略并保存第一个可用的
- `learn` — 记住每个站点的最佳策略
- `strategies` — 列出内置策略

### 示例
```bash
nulldpi start
nulldpi start --strategy "oob:+sni"
nulldpi test
nulldpi auto
sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

### 客户端设置
```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844
export ALL_PROXY=socks5://127.0.0.1:8845
```
