# Causeway

跨平台网络通路控制台。Go + Fyne 桌面 GUI + Bubble Tea TUI + Web 控制台，统一管理节点、分流、DNS 接管、规则数据源与网络模式。

支持节点协议：`trojan`、`vless`、`vmess`、`shadowsocks`、`hysteria2`、`tuic`、`socks`、`http`。sing-box 1.14 已移除 ShadowsocksR，`ssr://` 会明确拒绝。

![Causeway GUI 总览](docs/images/gui-overview.png)

标题栏和底部状态栏显示当前版本与构建号，例如 `v0.1.0 · build 20261202-15c6aa8`。

## 特性

- **桌面 GUI**：InkBridge 风格无边框标题栏，主屏居中，拖动、最小化、最大化、关闭与边缘缩放；六个功能页。
- **TUI**：Bubble Tea 全屏界面，7 个屏幕，窄屏单列 / 宽屏双列自适应。
- **Web UI**：内置设计稿页面与实时状态注入，普通用户启动，写操作走同一特权后端。
- **普通用户启动**：GUI/TUI/Web 不需要整窗 root；需要系统级写操作时用 `sudo -A` 单独弹出 askpass，或回退 `pkexec`。
- **五模式分流**：智能分流、代理境外、海外旅行、全局代理、流量直连；用户策略分代理 / 直连 / 拦截三组。
- **四类网络桥接**：公司、家庭、酒店旅馆、未知网络；未知网络固定最右，默认 fail-closed。
- **DNS 接管**：TUN + `dns_mode: hijack`，显式 DNS 地址配置 `hijack-dns` 路由，国内直连、海外走节点、广告域名 DROP；支持 DNS 备份/恢复与泄漏检查。
- **多源合并**：同一类别多个 URL 下载后规范化、去重、排序合并；合并结果未变化时不重写 rule-set。GeoIP/GeoSite 多镜像取首个有效源，数据库未变化时跳过导出。
- **原子写入**：配置与规则集通过临时文件 + rename 发布，中断不会留下半写配置。
- **Linux 数据面**：由本机 `sing-box` 执行；arm64 deb 内置 sing-box 1.14.6。

![规则数据源](docs/images/gui-rules-sources.png)

## 当前状态

| 平台 | UI / 配置模型 | 数据面 |
|---|---|---|
| Linux | 可用 | 已接入 sing-box TUN / mixed |
| Windows | 可编译 | 适配层待实现 |
| macOS | 可编译 | 适配层待实现 |

## 快速开始

### 构建

需要 Go 1.24+、CGO、OpenGL 与 X11 开发库：

```bash
sudo apt install gcc pkg-config libgl1-mesa-dev libx11-dev libxcursor-dev \
  libxrandr-dev libxinerama-dev libxi-dev libxkbcommon-dev libxxf86vm-dev

scripts/build-binary.sh dist/causeway
```

版本号来自 `version.txt`；build 号默认是 `YYYYMMDD-短提交SHA`，也可以通过 `VERSION` / `BUILD_ID` 覆盖。构建号显示在 GUI 标题栏与状态栏、TUI 顶栏、Web 顶栏和 `causeway version`。

### Debian / arm64

```bash
scripts/build-deb.sh arm64 /path/to/sing-box-arm64
# dist/causeway_0.1.0_arm64.deb
sudo dpkg -i dist/causeway_0.1.0_arm64.deb
sudo causeway import 'trojan://password@host:443?sni=example.com'
sudo causeway test
sudo systemctl enable --now causeway.service causewayd.service
```

完整说明见 [docs/INSTALL.md](docs/INSTALL.md)。

### 运行

```bash
causeway gui
causeway tui
causeway web 127.0.0.1:8787
causeway status
```

普通用户启动时，首次系统级操作通过 `sudo -A` 弹出 Fyne 授权框；sudo 免密时直接进入。密码只交给 sudo，不写入配置或日志。无图形会话时可先 `sudo -v` 缓存凭据，或使用 `sudo causeway tui`。

开发时可重定向目录，避免写 `/etc`：

```bash
export CAUSEWAY_CONFIG_DIR=$PWD/.dev/config
export CAUSEWAY_STATE_DIR=$PWD/.dev/state
export CAUSEWAY_RUNTIME_DIR=$PWD/.dev/run
causeway gui
```

## 界面

### GUI

![网络桥接](docs/images/gui-bridge.png)

### TUI

![TUI 诊断](docs/images/tui-diagnostics.png)

TUI 使用 `1-7` 切页，`r` 刷新，`t` 测试，`a` 应用，`m` 切换分流模式，`q` 退出。诊断页读取真实 `journalctl -u causeway.service`。

### Web

![Web 控制台](docs/images/web-dashboard.png)

## 路径

- 配置：`/etc/causeway/config.json`（0600）
- 状态 / 备份 / 规则集：`/var/lib/causeway/`
- 运行配置：`/run/causeway/config.json`
- 服务：`causeway.service`（sing-box 数据面）、`causewayd.service`（配置守护）
- 本地代理：`127.0.0.1:2080`
- TUN：`172.19.0.1/30`，DNS：`172.19.0.2`

## 文档

- [安装与卸载](docs/INSTALL.md)
- [架构与权限模型](docs/ARCHITECTURE.md)
- [配置参考](docs/CONFIGURATION.md)
- [版本与构建号](docs/VERSIONING.md)
- [测试与验证](docs/TESTING.md)
- [安全说明](SECURITY.md)
- [变更记录](CHANGELOG.md)

## 测试

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
```

测试覆盖 8 种协议导入、sing-box 配置检查、普通用户 askpass/helper、GUI 六页与标题栏、TUI 7 屏、Web API、DNS 接管、多源合并去重、无变化不重写规则，以及关闭 OpenWrt Passwall 后的代理 / TUN 连通性。测试方法与结果摘要见 [docs/TESTING.md](docs/TESTING.md)。

## 安全

- 配置目录权限 `0700`，配置文件 `0600`；凭据只在本地处理。
- 不在日志、测试报告或仓库中提交真实节点地址、密码、UUID。
- 特权 helper 通过 stdin/stdout JSON-line 通信；GUI/TUI/Web 进程本身不需要 root。
- 发现安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 第三方

- 内置 CJK 字体 `internal/gui/assets/DroidSansFallbackFull.ttf`，Apache License 2.0，见 [NOTICE.md](NOTICE.md)。
- 站点图标来自 `robinhoo1973/luci-app-causeway`（MIT），见 [NOTICE.md](NOTICE.md)。
- 运行时调用系统 `sing-box`，不把 sing-box 链接进本程序。

## License

MIT，见 [LICENSE](LICENSE)。
