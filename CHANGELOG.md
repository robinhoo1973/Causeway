# Changelog

## 0.4.6 - 2026-12-03

本版本来自一次多角色代码评审，集中修复安全边界、配置一致性和界面与实际状态不一致的问题。

### 安全

- Web 控制台（`causeway web`）：每次启动生成 256 位访问令牌，启动链接以 `#token=` 携带，页面读入 sessionStorage 后从地址栏移除；API 校验 `X-Causeway-Token`、Host 白名单和 Go `CrossOriginProtection`（拒绝跨源写请求），只接受 `application/json`，请求体上限 64 KB；默认只允许回环地址，监听其他地址必须加 `--insecure-listen`；首页禁止被嵌入，响应带 `no-store` / `nosniff`。浏览器通过 0600 临时重定向文件打开，令牌不出现在浏览器进程参数中；新增 `--no-browser`。
- 状态接口不再返回上游代理密码（显示为 `***`；保存时 `***` 表示保留原值）。
- Windows：`%ProgramData%\Causeway` 下的目录只允许 SYSTEM 与 Administrators 访问，不再继承 ProgramData 允许普通用户写入的 ACL；PowerShell 脚本改为 `-EncodedCommand`，参数经环境变量传递，修复引号注入。
- Linux 恢复 DNS 只写回 `/etc/resolv.conf` 当前指向的文件，不再信任状态文件中的任意路径；`dns_address` 必须是 IP 地址。
- 规则数据源类别改为白名单，防止生成规则集文件时路径穿越；askpass 临时目录在授权握手后删除。

### 配置一致性与可靠性

- 所有写操作经同一路径：跨进程文件锁（flock / LockFileEx）→ 读取磁盘上的最新配置 → 校验 → 原子写入。CLI、helper 与 causewayd 不再用各自过期的副本覆盖彼此的修改。
- 节点、上游、分流、桥接、DNS、数据源在保存前校验；校验失败时内存与磁盘都不改变。
- `config.json` 损坏时保留最后一次可用配置，拒绝写入、生成运行配置和应用，GUI/Web 显示错误；`causeway.service` 的 `ExecStartPre=causeway runtime` 也会失败，服务不会用损坏的配置启动。
- 节点凭据留空或为 `***` 时，只沿用同一节点（同名、同协议、同服务器）已保存的凭据；更换服务器或协议必须重新输入，避免把一个节点的密码发给另一台服务器。启用 obfs 的 Hysteria2 节点必须有 obfs 密码，保存时即报错，而不是到应用时才被引擎拒绝。
- 「应用」先用内嵌引擎在临时目录预检，通过后才替换运行配置并重启数据面；systemd 单元未安装时返回错误而不是静默成功；DNS 备份或配置快照失败作为警告返回。
- Windows/macOS：停止数据面不再连带结束 causewayd，守护进程重启数据面时不会结束自身。
- 规则数据源：同类来源部分失败时保留上一版规则集（状态 `held`）；没有旧规则集时才发布不完整的规则集（状态 `partial`），不再把缩水的规则标为就绪。
- 恢复系统 DNS 成功后删除 DNS 备份，下次接管时重新备份当时的设置。
- causewayd 按 `upstream.interval_seconds`（最少 30 秒）探测网络，只在运行配置变化时记录日志。

### 特权 helper 协议

- 请求带 `id`，响应可乱序返回；只读请求并行处理（最多 8 个），修改状态的请求按到达顺序串行执行；`status` 不再被耗时的数据源更新阻塞。
- 客户端为每个请求设置超时（默认 2 分钟，数据源更新 11 分钟）；helper 退出后立即失败并附带其 stderr 末尾；helper 内部 panic 转为错误返回。

### 桌面 GUI

- 所有后端调用移出界面线程，按钮显示「处理中…」并防止重复提交，窗口不再因耗时操作冻结。
- 只在状态变化时重建页面，保留未保存的输入、当前标签页和滚动位置；站点检测结果缓存 5 分钟，切换页面不再重复检测；应用、切换节点、重新探测、恢复 DNS、保存 DNS、停止或重启服务后清除站点检测与泄漏测试结果，不再显示过期的 PASS。
- 数据源「更新全部」的进行状态与结果跨页面保留，更新期间切换页面后按钮也会正确恢复。
- 后端不可用时停用所有编辑页；配置损坏时显示只读横幅。总览标题、侧栏和状态栏按实际状态显示，不再固定「网络通路一切正常」；通路图按当前网络模式的出口策略生成。
- 停止分流、恢复系统 DNS、启用/关闭 LAN 网关、重启服务、信任网络前需要确认。
- 节点表单基于完整的已保存节点编辑，保留界面未显示的字段（插件、obfs 类型等），新增名称、ALPN、gRPC 服务名和 Hysteria2 obfs 密码；TLS 指纹列表补全为 sing-box 支持的全部 uTLS 指纹，并保留导入链接中的取值（之前编辑任一字段都会清掉 `ios`/`edge` 等指纹，使 VLESS Reality 节点无法构建）；按钮改为「解析并导入」「保存并检查」，与实际行为一致。
- LAN 网关基于已保存配置编辑，不再丢失 bypass CIDR、IPv6 和额外接口；当前接口不在候选列表中时不再被静默替换。
- DNS 页的解析顺序按实际规则和配置的地址生成；泄漏测试结果直接显示 PASS / FAIL / 未验证；尚未生效的选项标注「尚未生效」。
- 去掉伪造的「命中测试 / 编译结果」样例，改为真实的引擎配置检查；数据源「自动更新」标注定时任务尚未实现。
- 次要文字颜色提高到 WCAG AA 对比度（≥ 4.5:1），状态标题按状态着色。
- 修复：表单把 TLS 指纹 `none` 写入配置会让 Shadowsocks / SOCKS / HTTP 节点被错误启用 TLS；配置生成也把 `none` 视为未设置。

### Web 控制台

- 总览状态、指标、节点详情、节点库和按钮执行结果接入本机后端；未接入的按钮以虚线标注为演示，样例卡片标注「样例数据」。
- 未授权、后端不可用、配置损坏和控制台已退出时显示明确状态，不再把静态样例当作本机状态展示。

### 已知限制

- DNS 的 IPv6、缓存、失败关闭、阻断 DoT、阻断已知 DoH、门户放行选项会保存，但运行配置尚未使用；GUI 已标注，泄漏测试显示为「未验证」。
- 数据源 `auto` / `update_time` 只保存设置，尚无定时任务；请手动「更新全部」或运行 `sudo causeway sources`。
- 上游 `mode` 的 `auto` 与 `always` 当前行为相同。
- Windows/macOS 不修改系统 DNS，只依赖 TUN 劫持；Windows ACL 与 PowerShell 的修改目前只做了交叉编译验证。

### 移除

- 删除终端 TUI：`causeway tui` 命令、`internal/tui` 包、Bubble Tea / Lip Gloss 及其 14 个间接依赖，以及 Web 原型中的 TUI 演示和截图。
- SSH / 无图形环境改用 CLI（`causeway status|test|apply|import|use|lan|dns`），或在目标机运行 `causeway web --no-browser` 并用 `ssh -L 8787:127.0.0.1:8787 <host>` 访问。
- 未知命令（包括已移除的 `causeway tui`）现在打印“未知命令”并以退出码 2 结束，不再输出用法后返回 0；Windows 上不再为未知命令触发 UAC；新增 `causeway help`。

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
