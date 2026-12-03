# Changelog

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
