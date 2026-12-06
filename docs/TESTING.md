# 测试与验证

## 自动化测试

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race -tags with_utls,with_quic,with_gvisor ./...
```

覆盖：

- URL 解析：trojan / vless / vmess / ss / hysteria2 / tuic / socks / http；SSR 明确拒绝。
- sing-box 配置生成与内嵌引擎构造检查；TLS 指纹 `none` 不会给 Shadowsocks/SOCKS/HTTP 启用 TLS；启用 obfs 的 Hysteria2 节点必须有 obfs 密码。
- DNS：direct detour 省略、显式 dns_address 的 `hijack-dns` 路由顺序；Windows DNS 备份解析。
- 数据源：多源合并、去重、无变化不重写、同类来源部分失败时保留上一版规则集、CIDR/域名解析。
- 配置：跨进程文件锁串行化写入，两个 Service 互不丢失修改，损坏的配置不会被覆盖，非法保存不落盘，凭据不会被带到另一台服务器，上游密码掩码往返。
- helper 协议（含子进程假 helper）：慢请求不阻塞 `status`，修改状态的请求按顺序串行，超时与 panic 返回错误，helper 退出后立即失败。
- Web：缺失/错误令牌返回 401，外部 Host、跨源写请求、非 JSON 请求被拒绝，首页禁止嵌入，非回环监听需要显式允许。
- GUI（Fyne test driver，无需显示器）：后端调用不阻塞界面且防重复提交，后端不可用时停用编辑，总览标题随服务状态，状态未变化不重建页面，LAN/节点保存保留表单未显示的字段与 uTLS 指纹，站点检测在切换页面时复用缓存、应用后重新检测，应用后清除过期的泄漏测试结果，数据源更新跨页面重建后正确恢复。
- CLI：未知命令（包括已移除的 `causeway tui`）以退出码 2 报错。

## 端到端验证矩阵

历史验证在 arm64 Linux（Fyne/X11 桌面、systemd、内嵌 sing-box 1.14.6）上执行，包含：

| 领域 | 内容 |
|---|---|
| CLI | version、status、runtime、test、network、helper、8 协议导入、错误路径、空节点拒绝 |
| Helper API | 节点保存/测试、上游、分流、桥接、DNS、数据源保存、信任、探测、日志 |
| GUI | 主屏居中、六页渲染、标题栏拖动/最大化/还原/关闭、askpass |
| Web | 服务启动、`/api/status`、节点导入、节点检查、网络检测、Headless 截图 |
| 网络 | OpenWrt Passwall 关闭后的直连基线、本地代理、TUN 直连、8 站点探测、DNS 恢复、Passwall 恢复 |
| 数据源 | 首次有变化更新、第二次 0 变化 / 7 未变化 |

## 手工验收

### GUI

```bash
causeway gui
```

检查：

1. 窗口首选 1120×680；可用画布更小时按画布收缩，在当前主屏居中（不要求固定坐标）。
2. 七页切换后窗口尺寸不变。
3. 标题栏拖动、最大化、还原、关闭正常。
4. 总览 8 个站点图标完成检测。
5. 普通用户首次系统操作出现 askpass，取消不写入配置。

### Web 控制台

```bash
causeway web --no-browser
```

检查：

1. 终端打印 `http://127.0.0.1:8787/#token=…`；不带令牌打开页面显示“未授权”横幅且不显示本机数据。
2. 用打印的链接打开后，地址栏不再包含令牌，刷新页面仍保持授权；总览、节点详情显示本机状态，虚线按钮只显示演示说明。
3. 停止 `causeway web` 后页面在 15 秒内显示“无法连接 causeway”，不会继续展示为正常状态。
4. SSH 远程：目标机运行上述命令，本机执行 `ssh -L 8787:127.0.0.1:8787 <host>` 后打开打印的链接；本地端口与远端不一致时请求被 Host 校验拒绝（403）。

### 网络

无 Passwall / 无其他透明代理环境下：

```bash
sudo causeway apply
sudo systemctl start causeway.service
curl -x http://127.0.0.1:2080 -o /dev/null -w '%{http_code}\n' https://www.google.com/generate_204
curl -o /dev/null -w '%{http_code}\n' https://www.google.com/generate_204
```

两条都应返回 `204`。测试完成：

```bash
sudo systemctl stop causeway.service causewayd.service
# 用 DNS 页/Helper 恢复系统 DNS
sudo systemctl start passwall   # 如果之前关闭了外部代理
```

## 跨平台构建检查

Linux 主机上可对非 GUI 包做交叉编译检查：

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags with_utls,with_quic,with_gvisor ./internal/app ./internal/webui ./internal/platform ./internal/config ./internal/core ./internal/version
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -tags with_utls,with_quic,with_gvisor ./internal/app ./internal/webui ./internal/platform ./internal/config ./internal/core ./internal/version
```

GUI 的 Windows/macOS 构建需要对应平台的 CGO 图形工具链；`.github/workflows/platform-build.yml` 在 macOS/Windows runner 上构建原生二进制。

## CI

`.github/workflows/ci.yml` 在 push / PR / workflow_dispatch 时执行：

- `go vet ./...`
- `go test -race -tags with_utls,with_quic,with_gvisor ./...`
- `go build -trimpath -o dist/causeway ./cmd/causeway`

CI 安装 Fyne 所需的 CGO/OpenGL/X11 开发库；arm64 deb 仍建议在目标架构构建，因为 GUI 需要目标架构的 CGO/OpenGL/X11 依赖；sing-box 已内嵌，不再需要单独准备引擎。

## 0.2.0 单二进制验证

在 radxa arm64 目标机上执行：

- `dpkg -L causeway` 只包含 `/usr/bin/causeway`，不存在外部 `sing-box`。
- `causeway test` 返回 `engine: embedded sing-box 1.14.6`。
- systemd 以 `/usr/bin/causeway dataplane` 启动，mixed 2080、TUN 和 DNS hijack 正常。
- GeoIP/GeoSite 数据源刷新使用进程内导出，规则文件可被内嵌引擎加载。
- GUI、TUI、Web 均显示 `v0.2.0` 与构建号。
- 用隔离配置和本机 HTTP 节点验证代理链路：`example.com`、`github.com` 返回 200。
- 停止服务后 tun0、策略路由和 DNS 接管均恢复。
- 官方 sing-box 1.14.6 与内嵌版本在同一外部节点上表现一致；当时该外部节点的 TLS 中继返回非 TLS 数据，属于节点/链路问题，不作为内嵌回归。

## 0.3.0 多节点验证

在 pi 目标机（NanoPi-R5S，arm64，Debian 13）执行：

- 从 OpenWrt Passwall 转换 39 个节点：3 个 VLESS、18 个 Trojan、15 个 TUIC、3 个 Hysteria2；4 个 SSR 和 1 个分流占位节点跳过。
- `causeway nodes import` 一次导入 39 个节点，活动节点为 Passwall 的 TWN-RTY。
- 39 个节点全部通过 `causeway test` 配置构造检查。
- 实际连通性：TWN-RTY（VLESS Reality）、TWN-HY2、香港 TUIC 节点均返回 Google 204 / GitHub 200。
- GUI 节点页显示节点库；GUI 选择节点并点击“切换并应用”后，活动节点与运行配置同步切换。
- TUI 在 radxa 目标机完成两条链接导入、节点列表显示和 `n` 切换，配置中活动节点随之变化。
- Web API `POST /api/nodes/activate` 与页面节点选择器工作正常。

## 0.4.0 LAN 网关验证

在 NanoPi R5S（Debian 13，arm64）上使用隔离配置和本机 HTTP 节点验证：

- 建立 `lanprobe` network namespace + veth 接入 `br-lan`，客户端 `192.168.50.200/24`，网关 `192.168.50.1`。
- LAN 客户端访问路由器自身：`ping 192.168.50.1` 通，未被策略路由劫持。
- LAN 客户端访问外部 HTTPS：HTTP 200，经 `br-lan → mark 0x1 → table 1001 → tun0 → 节点`。
- LAN 客户端向 `172.19.0.2:53` 查询：DNS `rcode 0`，接管有效。
- `fail_mode=closed` 清理后 guard 表阻断 LAN 转发，外部请求返回 000。
- cleanup 后无 `causeway_lan*` nft 表、无 `fwmark 0x1` ip rule、表 1001 无残留路由，tun0 消失。
- 生产配置未被测试节点污染；测试后服务停止、节点仍为 0。

限制：Windows/macOS 仅保留配置/状态接口，规则安装返回“仅支持 Linux”；IPv6 和 `dns.mode=listen` 尚未实现。

## 0.4.5 托盘行为验证

- 关闭主窗口后窗口从 taskbar 消失，进程与 tray 图标保留。
- tray 菜单：显示主界面、关于 Causeway、帮助、退出 Causeway。
- “显示主界面”恢复窗口并刷新内容；关于/帮助打开对话框；退出后进程数为 0。
- 状态栏“隐藏到托盘”按钮只隐藏，不直接退出。

## 安全注意

测试不要提交真实节点 URL、密码、UUID、订阅链接或包含这些信息的截图。GUI/Web 截图中应使用示例节点或脱敏数据。
