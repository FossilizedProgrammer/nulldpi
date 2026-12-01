# NullDPI

[English](README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · [Español](README.es.md) · **简体中文**

一个 Linux 命令行工具，尝试通过**无需 root 的本地代理**绕过 DPI 过滤，并在需要时启用
基于内置数据包引擎的高级**数据包级**模式。

主要目标：通过你自己的直连绕过过滤，不使用中继、不使用 VPN。第一阶段专注于 Linux
和 CLI。

---

## 1) 架构

```
                        默认模式（无需 root）
┌──────────┐  HTTP CONNECT  或  ┌──────────────────────────────┐
│ browser/ │  SOCKS5 CONNECT   │      NullDPI（本地代理）      │
│   app    │ ───────────────►  │  ┌────────────────────────┐  │
└──────────┘                   │  │ DoH resolver           │  │
                               │  ├────────────────────────┤  │
                               │  │ desync engine:         │  │
                               │  │  tlsrec / split /      │  │
                               │  │  disorder / oob /      │  │
                               │  │  chunk / tlsminor      │  │
                               │  └────────────────────────┘  │
                               └───────────────┬──────────────┘
                                               │ 直接 TCP
                                               ▼
                                         互联网 / 服务器

                        高级模式（需要 root）
┌──────────┐    nftables     ┌──────────────┐   NFQUEUE 200   ┌─────────────┐
│  系统    │ ──────────────► │ packet engine│ ◄────────────── │  recipes    │
└──────────┘   (kernel)      │  + Lua       │                 │             │
                               └──────────────┘                 └─────────────┘
```

### 为什么有两种模式？

- packet 模式通过 **NFQUEUE** 从内核取包，并需要 **root** 来操纵数据包（fake、
  修改 TTL、重算 checksum 等）。其引擎位于 `upstream/`，与代理分离。
- 为了主要目标（无需 root），实现了一个本地代理，在用户空间应用有效的 TCP 层
  技术：
  - **tlsrec**：把 ClientHello 拆成两个 TLS 记录（符合 TLS 标准，但在某些网络中
    只能通过握手，约 64KB 后卡住）
  - **split / sni-split**：在任意偏移或 SNI 内部切割，支持多个切点
  - **disorder**：第一段以 `TTL=1` 发送，只有 DPI 能看到，服务器稍后通过重传
    收到
  - **oob**：在切点边界发送一个带 `MSG_OOB` 的紧急字节
  - **chunk**：切成等大的块
  - **tlsminor**：修改 TLS 记录的 minor 版本
  - **dcsmix**：修改纯 HTTP 中 Host 的大小写
  - **fake**（仅 root/CAP_NET_RAW）：在真实数据前发送带随机 seq 和低 TTL 的诱饵
    ClientHello；DPI 会看到它，服务器丢弃它
- 同时启动两个监听器，两者使用同一个 desync 引擎：
  **HTTP proxy**（默认 `127.0.0.1:8844`）和 **SOCKS5**（默认 `127.0.0.1:8845`）。
  SOCKS5 只支持 `CONNECT`，仅 loopback，可选用户名/密码
  (`--socks-auth user:pass`)。
- 在此环境中 DNS 也被污染；代理自己通过 **DNS-over-HTTPS**（默认 `1.1.1.1`）
  解析域名，缓存结果，并拒绝伪造响应（bogon、loopback、封锁页面地址等）。
- 每个域名的成功策略会被学习 (`learn`)，下次对该域名自动应用，即使全局策略
  为 `none`。

---

## 2) 构建

前提：Go 1.22 或更新。

```bash
go build -o nulldpi ./cli
go build -o nulldpi-desktop ./desktop
```

packet 模式的引擎源码在 `upstream/`（克隆得到），代理模式不需要。

完整的多语言指南（波斯语、英语、俄语、西班牙语、中文）位于 `cli/README.md` 和
`desktop/README.md`。

---

## 3) 命令

```bash
./nulldpi start                 # 本地代理：HTTP 8844，SOCKS5 8845
./nulldpi status                # 状态 + 客户端设置提示
./nulldpi test                  # 测试 YouTube/Facebook/WhatsApp/Telegram
./nulldpi test --domains all    # 测试所有目标（含 Instagram 和 X）
./nulldpi auto                  # per-host 学习，全局策略设为 none
./nulldpi learn                 # 为每个站点单独学习策略
./nulldpi learn --reset         # 清除 per-host 记忆
./nulldpi restart               # 使用保存的配置重启
./nulldpi stop
./nulldpi strategies            # 列出策略

# 高级 packet 模式（root）：
./nulldpi start --mode packet --dry-run   # 仅显示 nft/engine 命令
sudo ./nulldpi start --mode packet
sudo ./nulldpi stop
```

常用选项：

| 选项 | 说明 |
|---|---|
| `--port N` | HTTP 代理端口（默认 8844） |
| `--socks-port N` | SOCKS5 代理端口（默认 8845） |
| `--socks-auth U:P` | 启用 SOCKS5 用户名/密码 |
| `--http-mod M` | 纯 HTTP 调整；目前为 `dcsmix` |
| `--fake-ttl N` | 诱饵包 TTL（默认 4，仅 root） |
| `--fake-md5` | 为诱饵包添加 TCP MD5 签名（仅 root） |
| `--fake-sni NAME` | 诱饵包内的 SNI（仅 root） |
| `--strategy S` | 策略名，例如 `oob:+sni` 或 `split:10`（默认 `none`） |
| `--mode proxy\|packet` | 运行模式 |
| `--doh URLS` | 逗号分隔的 DoH 端点 |
| `--timeout SEC` | 每个请求的超时 |
| `--domains LIST` | `default`、`all` 或名称列表 |

设置保存在 `~/.config/nulldpi/config.json`，PID/日志在
`~/.local/state/nulldpi/`。

---

## 4) 策略

切分位置可以是绝对数字或锚点：`sni`、`sni_mid`、`sni_end`、`host`、`mid`、
`end`、`null`，带偏移如 `3+sni` 或 `-1+sni_end`。多个位置用逗号分隔
(`split:1,3,7`)，步骤用 `/` 链接。

| 策略 | 作用 |
|---|---|
| `tlsrec:<pos>[:delay]` | 把 ClientHello 拆成两个 TLS 记录，在 `pos` 切分（默认 SNI 中间） |
| `sni-split[:delay]` | 在 SNI 名称内拆成两个 TCP 段 |
| `split:<pos>[:delay]` | 在任意偏移/锚点切分（逗号分隔多个点） |
| `disorder:<pos>[:delay]` | 第一段以 `TTL=1` 发送，稍后重传到达；DPI 失去顺序 |
| `oob:<pos>[:delay]` | 在切点边界发送一个带 `MSG_OOB` 的紧急字节 |
| `chunk:<size>[:delay]` | 切成等大的块 |
| `tlsminor:<ver>` | 重写 TLS 记录的 minor 版本 |
| `first-byte` | 第一个字节后切分 |
| `fake[:delay]` | 在真实数据前发送诱饵 ClientHello；**仅 root 或 CAP_NET_RAW** |
| `none` | 仅 DoH 活跃，不做操纵 |

默认 `none`；最佳做法是运行 `learn`，为每个域名找到并保存合适的策略。
链式示例：

```bash
./nulldpi learn
./nulldpi start
./nulldpi start --strategy "oob:+sni"
./nulldpi start --strategy "oob:+sni/chunk:5"
./nulldpi start --strategy "split:1,3"
```

片段间默认延迟 10ms，避免内核重新合并。如果页面在几十 KB 后卡住，去掉
`tlsrec` 并尝试 `oob:+sni`。

### 权限级别

NullDPI 在运行时检测权限级别并相应启用功能：

| 访问 | 功能 |
|---|---|
| root 或 `CAP_NET_RAW` | 所有策略，包括带 `--fake-ttl`/`--fake-md5`/`--fake-sni` 的 `fake`，以及 `--mode packet` |
| 无 root | 仅用户空间策略：`tlsrec`、`split`、`disorder`、`oob`、`chunk`、`tlsminor`、`first-byte`、`dcsmix` |

- 如果在权限不足时选择 `fake`，程序会在**启动前**以明确错误停止。
- `auto` 和 `learn` 仅在权限足够时添加 `fake` 候选，因此普通运行不会有点lessly
  失败的测试。
- 需要 root 的已学策略在无 root 运行时会被忽略。
- `status` 显示 `privileges:` 行，以便知道哪些功能处于活动状态。

`learn` 分别测试每个域名，并把返回**真实页面正文**的第一个策略保存到
`~/.local/state/nulldpi/learned.json`；代理在 CONNECT 时先查该域名的记忆，再查
全局策略。`auto` 做同样的事，最后把全局策略设为 `none`，因为技巧只对被过滤的
站点需要，应用到其他域名可能拖慢或阻塞流量。`auto`/`learn`/`test` 在评估候选时
忽略 per-host 记忆，以保证结果真实。

---

## 5) 本环境中的真实测试结果

测试环境：Linux，非 root 用户，系统 DNS 对被过滤域名返回伪造地址
`10.10.34.36`。所有测试都是代理内部的**直接 TCP 连接**，未使用任何外部代理。

| 站点 | 直连（系统 DNS） | 通过代理 | 学到的策略 |
|---|---|---|---|
| YouTube | fail | 200（整页） | `oob:+sni` |
| Facebook | fail | 200（整页） | `oob:+sni` |
| WhatsApp Web | fail | 200（整页） | `oob:+sni` |
| Reddit | — | — | 未测试 |
| Instagram | — | — | 未测试 |

说明：

- "直连"失败主要因为 **DNS 被污染**；DoH 之后，被过滤站点还会遇到
  **ClientHello 后的 RST**（SNI-DPI）。
- 以前 `tlsrec` 返回 HTTP 200，但 DPI 在约 64KB 后静默杀死连接；浏览器永远停在
  "transferring data"。现在 `test` 真正读取页面正文（32KB）并报告为 `stalled`。
- `oob:+sni` 在两个段之间发送一个紧急字节：TLS 流保持完整，但 DPI 无法重建
  ClientHello。在此网络中，整页用此策略即可下载。
- 在未过滤域名（如 Cloudflare）上应用 `none` 策略；`oob` 在那里可能造成卡顿，
  因此全局策略为 `none`，技巧仅 per-host。
- Reddit 在默认列表中替换了 Telegram，尚未在此网络测试；运行
  `nulldpi test --domains reddit` 获取真实结果。
- 结果取决于你的网络；务必在自己的网络上运行 `auto` 和 `test`。

---

## 6) 客户端设置

```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844

# 或者给需要 SOCKS5 的应用：
export ALL_PROXY=socks5://127.0.0.1:8845
```

对于浏览器或应用，手动把 HTTP 代理设为 `127.0.0.1:8844`，或 SOCKS5 代理设为
`127.0.0.1:8845`。两者共享一个引擎和一个策略。

使用 curl 的示例（root 下还可以启用诱饵）：

```bash
sudo ./nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

```bash
curl --socks5-hostname 127.0.0.1:8845 https://www.youtube.com/
```

SOCKS5 目前只支持 `CONNECT`（TCP）：仅 loopback，可选用户名/密码（RFC 1929），
且没有 `UDP ASSOCIATE`（因此 UDP/QUIC 不会通过）。

带认证：

```bash
./nulldpi start --socks-auth me:secret
curl --socks5-hostname me:secret@127.0.0.1:8845 https://www.youtube.com/
```

如果浏览器使用 QUIC，UDP 流量不会通过代理；如有问题请在浏览器中禁用 QUIC。

---

## 7) packet 模式（可选，root）

前提：

- 构建数据包引擎：
  ```bash
  cd upstream
  make -C nfq2            # 在 nfq2/ 生成可执行文件
  ```
  所需包：
  - Debian/Ubuntu：`build-essential zlib1g-dev libnetfilter-queue-dev libmnl-dev libluajit-5.1-dev`
  - Fedora：`gcc make zlib-devel libnetfilter-queue-devel libmnl-devel luajit-devel`
- `nftables` 和支持 NFQUEUE 的内核。
- root。

NullDPI 会自动在 `upstream/nfq2/` 中找到引擎。如果在别处：

```bash
export NULLDPI_ENGINE=/path/to/engine
```

Lua 脚本也自动从 `upstream/lua/` 选择。手动指定：

```bash
export NULLDPI_LUA_INIT=/path/to/core.lua,/path/to/rules.lua
```

然后：

```bash
sudo ./nulldpi start --mode packet
```

此命令创建名为 `inet nulldpi` 的 nftables 表，把 TCP 80/443 和 UDP 443 的首包
送入队列 200，然后用其示例命令（`fake` + `multisplit`）运行引擎。`stop` 会同时
清理进程和 nft 规则。

不实际运行而查看精确命令：

```bash
./nulldpi start --mode packet --dry-run
```

在 packet 模式中查找策略，请使用 `upstream/` 中随引擎附带的搜索工具（需要
root）。

packet 模式未在本环境测试（无 root 且无 NFQUEUE 库）。

---

## 8) 限制

- IP 级封锁（如本次测试中的 Telegram）本地代理无法解决。
- 代理覆盖 TCP（HTTP CONNECT 和 SOCKS5 CONNECT）；UDP/QUIC 和专有协议（如
  MTProto）不覆盖。
- `fake` 需要 raw socket（root 或 `CAP_NET_RAW`），目前仅支持 IPv4 目标；
  诱饵包故意不含 ACK 标志，以便服务器静默丢弃，不损害真实连接。
- `seqovl` 和 `udp-fake` 尚未进入代理引擎；其等价功能在 `--mode packet` 中
  可用。
- `disorder` 会给连接增加短暂 RTO（重传），在不接受重排序的服务器上可能
  失败；`oob:+sni` 是更快更安全的选择。
- `tlsrec` 在某些网络中只通过握手，之后阻塞连接；如果页面半加载，切换到
  `oob:+sni`。
- 如果 DoH 端点被封锁，用 `--doh` 提供另一个。
- 伪造响应过滤器也拒绝私有/loopback 地址，因此内部网络名称（如 `nas.local`）
  不会通过代理解析。`localhost` 有例外；其余请使用直接 IP。
- 面向用户的工具（systemd 服务、PAC、GUI）不在第一阶段。
- 在 Windows 上代码可编译且代理可用，但 `oob`（紧急数据）和 `fake`（raw
  socket）不可用，packet 模式仅限 Linux。

---

## 12) 自动构建与发布

`.github/workflows/build.yml` 在每次 push 和 PR 时运行测试（`gofmt`、`go vet`、
`go test`），并为四个目标构建二进制：

- `nulldpi-linux-amd64`
- `nulldpi-linux-arm64`
- `nulldpi-windows-amd64.exe`
- `nulldpi-darwin-arm64`

推送版本标签时，相同二进制会自动附加到 GitHub release：

```bash
git tag v0.4.0
git push origin v0.4.0
```

仓库中不保存任何编译文件；`.gitignore` 忽略二进制、`dist/` 目录、`.freebuff/`
和预编译库。

---

## 9) 项目结构

```
cli/           命令行代码（Go）
desktop/       桌面应用（Fyne）
main.go        CLI 和帮助
config.go      设置与 XDG 路径
daemon.go      start/stop/status/restart/serve
proxy.go       本地 HTTP/CONNECT 代理
socks.go       SOCKS5 监听器（CONNECT + auth），共享同一 desync 引擎
desync.go      多记录 ClientHello 解析与策略引擎
doh.go         DNS-over-HTTPS + 缓存 + 拒绝伪造响应
learn.go       per-host 策略记忆与 learn 命令
probe.go       test 与 auto
packet.go      数据包级模式 + nftables
rawfake.go     诱饵包构造（decoy、TTL、md5、SNI）
platform_unix.go   Linux/BSD/macOS 的 raw socket、TTL 与 OOB
platform_windows.go Windows 版本（无 OOB 与 raw 包）
rawfake_test.go 诱饵包构造与访问控制测试
probe_test.go  test/learn 中卡顿检测测试
desync_test.go 策略引擎与 DNS 过滤测试
.github/workflows/build.yml 自动构建 Linux/Windows/macOS + 发布
upstream/      数据包引擎源码（用于 packet 模式）
```

---

## 10) 建议的下一步（第二阶段）

1. 支持 upstream SOCKS5/HTTP 以绕过 IP 级封锁。
2. 覆盖 UDP/QUIC（SOCKS5 `UDP ASSOCIATE`）或自动将浏览器重定向到 TCP。
3. 每用户 systemd 服务与 PAC，自动配置客户端。
4. 使用引擎搜索工具自动测试 packet 模式，并把结果映射到 CLI 策略。
5. 检测连接中途断开，并自动提升该域名的策略。
6. 为诱饵包覆盖 IPv6，并把 `seqovl` 加入代理引擎。

---

## 11) 技术与选型理由

项目中的所有方法都使用用户空间中公开且熟知的 DPI 绕过技术：

| 技术 | 为什么有效 |
|---|---|
| 在 SNI 处切分 ClientHello | 简单过滤器只看到包含完整名称的包 |
| TLS 记录重组（`tlsrec`） | 重组 TCP 但只读一个记录的过滤器会被迷惑 |
| `TTL=1` 重排序（`disorder`） | DPI 看到顺序，服务器在重传后正确重组 |
| 紧急字节（`oob`） | 过滤器的计数器/解析器在带外数据上崩溃 |
| 多重切分与 `chunk` | 为重组和模式匹配提供额外边界 |
| `tlsminor` | 某些过滤器对记录版本敏感 |
| `dcsmix` | 逐字母匹配 Host 的过滤器 |
| DoH + 拒绝伪造响应 | 去除被污染的 DNS 和封锁页面 |
| per-host 记忆 | 每个站点用真正对其有效的技术重新打开 |

### 故意未实现的内容

- **seqovl 和基于 UDP 的 fake**：需要带完整流控制的 NFQUEUE/raw socket；其等价
  功能在 `--mode packet` 中可用。（基于 raw socket 的 `fake` 已实现。）
- **`UDP ASSOCIATE`/udp-fake**：当前 desync 引擎是 TCP；QUIC 尚未覆盖（见限制）。
- **内核驱动/服务**：与操作系统相关且无 root 不可能；其实现了 TCP 等价物
  (`split`、`disorder`、基于 SNI 的切分)。
- **真正的随机切分 (`random`)**：不可复现，且在自动搜索中没有固定位置；同样
  效果可通过 `split:<数字>` 获得。
```
