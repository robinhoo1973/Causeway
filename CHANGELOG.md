# Changelog

## 0.4.5 - 2026-12-03

- 关闭主窗口改为隐藏到系统托盘，不再直接最小化/退出。
- 托盘菜单新增“关于 Causeway”和“帮助”。
- 底部状态栏“退出”改为“隐藏到托盘”；真正退出只保留在托盘菜单。

## 0.4.4 - 2026-12-03

- LAN 网关的 LAN 接口改为系统接口下拉选择，新增 `causeway lan interfaces`；只列有 IPv4、非默认路由、非 TUN/VPN 的候选接口。
- GUI 页面切换时重新拉取状态，修复外部 CLI 修改 LAN 网关后页面显示滞后。
- 页面标题按节点配置状态动态更新。

## 0.4.3 - 2026-12-03

- 修复 `/etc/resolv.conf` 为符号链接且没有 `resolvectl` 时 DNS 接管失败。
- DNS 接管改为写入符号链接目标（例如 `/run/resolvconf/resolv.conf`），保留原文件备份。
- GUI 无节点状态标题修复纳入本版本。

## 0.4.2 - 2026-12-03

- 修复 Linux DNS 接管只备份不写入系统解析器的问题。
- 新增 `causeway dns apply|backup|restore`；systemd 启停自动接管/恢复。
- 无 `resolvectl` 的系统写 `/etc/resolv.conf`；有 `resolvectl` 时绑定到 TUN。
- GUI 总览在未配置节点时不再显示“网络通路一切正常”。

## 0.4.1 - 2026-12-03

- 修复 LAN 网关 TUN 探测把 Tailscale 等非 Causeway `tun` 接口误认为数据面接口。
- 现在只接受 sing-box 路由表 2022 的默认接口，或 `tunN` / `causewayN` 命名。

## 0.4.0 - 2026-12-03

LAN 网关。

- 新增 `lan_gateway` 配置：接口、LAN CIDR、bypass CIDR、NAT、fail mode、DNS endpoint。
- Linux 使用 nftables mark + 独立路由表把 LAN 转发流量送入现有 TUN，复用节点、分流与 DNS。
- 新增 `causeway lan enable|disable|status|apply|cleanup`。
- systemd 启停自动安装/清理规则；默认 fail-open。
- GUI 增加“LAN 网关”页；TUI 增加 LAN 页和 `e`/`d` 开关；Web 增加 `/api/lan/save`。
- Windows/macOS 显示为暂不支持，功能至少完整支持 Linux。

## 0.3.1 - 2026-12-03

关闭到托盘。

- GUI 点击关闭按钮或系统关闭时隐藏窗口，不再直接退出。
- 系统托盘菜单提供“显示主界面”和“退出 Causeway”。
- 标题栏关闭按钮与原生窗口关闭走同一路径。
- 新科技风格 Causeway 图标：窗口、自定义标题栏、侧栏、系统托盘、桌面菜单与 deb 图标。
- 底部状态栏增加“退出”按钮。

## 0.3.0 - 2026-12-03

多节点切换。

### 节点库
- 配置新增 `nodes` 节点库，保留 `node` 作为当前活动节点。
- GUI 节点页显示已保存节点，可“切换节点”或“切换并应用”；分享链接导入后自动加入节点库。
- TUI 节点页按 `i` 粘贴链接导入，按 `n` 循环切换已保存节点。
- Web 控制台增加节点选择器与切换接口。
- CLI 新增 `causeway nodes`、`causeway nodes import <json>`、`causeway use <name> [--apply]`。
- 导入链接会加入节点库并设为当前节点；重复名称覆盖同一条目。
- 旧配置中的单节点在加载时自动并入节点库。

### Passwall 迁移
- 新增 `scripts/migrate-passwall.py`，把 `uci show passwall` 转成 Causeway 节点 JSON。
- 支持 Xray VLESS/Trojan、Trojan-Plus、sing-box TUIC/Hysteria2/Trojan。
- SSR 和分流占位节点会跳过并列出原因。

## 0.2.0 - 2026-12-03

单二进制版本。

### 数据面
- sing-box 1.14.6 改为 Go 库内嵌，编译进 `causeway`，部署不再需要第二个引擎二进制。
- 新增 `causeway dataplane` 子命令；Linux systemd、Windows/macOS 进程管理统一启动该子命令。
- 构建启用 `with_utls,with_quic,with_gvisor`，覆盖 VLESS Vision、Hysteria2/TUIC 和 gVisor TUN。
- GeoIP/GeoSite 转换改为进程内实现，不再调用外部 `sing-box export`。
- 内嵌 sing-box 的 `/run/causeway/config.json` 检查、Apply 前校验和运行日志保持原行为。

### 许可
- 项目许可由 MIT 改为 GPL-3.0。
- 增加内嵌 sing-box 的版权、许可来源和名称/关联限制说明。

### 打包与构建
- arm64 deb 只包含一个数据面可执行文件，删除 `/usr/lib/causeway/bin/sing-box`。
- systemd `ExecStart` 改为 `/usr/bin/causeway dataplane`。
- Windows TUN 使用 sing-tun 内置 wintun 加载器，不再要求外置 `wintun.dll`。
- 构建脚本改用 Go 1.26 工具链，并为三个平台统一附加内嵌引擎构建标签。

## 0.1.0 - 2026-12-02

首个可运行版本。

### 数据面
- sing-box 1.14.6 TUN + mixed 2080。
- trojan / vless / vmess / shadowsocks / hysteria2 / tuic / socks / http。
- 五模式分流、用户策略、四类网络桥接。
- DNS TUN hijack、显式 `dns_address` 的 `hijack-dns` 路由、DNS 备份/恢复。
- 修复 DNS bootstrap `detour=direct` 导致 sing-box 启动失败。

### 数据源
- 同类别多 URL 合并去重。
- 合并结果未变化时不重写 rule-set；Geo 数据库未变化时跳过导出。
- 规则数据源更新进度条与异步更新，UI 不再假死。

### 界面
- Fyne GUI：InkBridge 风格无边框标题栏、主屏居中、拖动/最大化/还原/关闭、六页。
- 总览 8 站点连通性图标。
- TUI 7 屏、终端尺寸自适应、真实 journalctl 日志。
- Web 控制台、本地 API、实时状态注入。
- 普通用户启动 + `sudo -A` askpass / `pkexec` 回退。
- 修复页面内容撑大窗口、桥接卡片裁切、数据源状态本地化、静态假日志和静态 DNS 状态。

### 平台
- Windows：UAC 提权、进程化 sing-box 数据面、`%ProgramData%` 路径、DNS 备份/恢复、`route print`/`getmac` 网络指纹。
- macOS：sudo askpass、进程化 sing-box 数据面、`/usr/local/etc/causeway` 路径、`networksetup` DNS、`route`/`ifconfig` 网络指纹。
- Linux 继续使用 systemd。

### 工程
- deb 打包、systemd 单元、桌面启动器、askpass symlink。
- arm64 端到端验证：CLI、Helper、GUI、TUI、Web、关闭 Passwall 网络场景。
- CI 构建与测试 workflow。
