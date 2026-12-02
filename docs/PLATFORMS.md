# 平台支持

## 状态

| 平台 | 界面 | 数据面 | 权限 |
|---|---|---|---|
| Linux | GUI / TUI / Web | systemd + sing-box TUN | 普通用户 + sudo askpass |
| Windows | GUI / TUI / Web | 进程管理 + sing-box TUN | UAC 提权 |
| macOS | GUI / TUI / Web | 进程管理 + sing-box TUN | 普通用户 + sudo askpass |

Linux 已做完整端到端测试；Windows/macOS 适配层已加入，非 GUI 包通过交叉编译检查，GUI 需要对应平台 CGO 工具链。`.github/workflows/platform-build.yml` 会在 macOS/Windows runner 上构建原生二进制；当前开发主机不是 Windows/macOS，仍需在对应系统做真机连通性验收。

## Windows

- 启动 GUI/TUI/Web/写命令时，如果进程不是管理员，使用 UAC 重新启动自身。
- `sing-box.exe` 由进程管理器启动，运行日志在状态目录的 `dataplane.log`。
- 路径：`%ProgramData%\Causeway\config|state|run`。
- TUN 需要 `wintun.dll`，应与 `sing-box.exe` 放在同一目录；缺失时数据面启动失败，日志会给出原因。
- 当前不提供签名安装包；可以从源码构建：

```powershell
$env:CGO_ENABLED = "1"
# 需要 MinGW-w64 gcc 和 Fyne 的 Windows CGO 依赖
scripts\build-windows.ps1 -Out dist\causeway.exe
```

Windows 下建议使用官方 sing-box Windows zip 中的 `sing-box.exe` 和 `wintun.dll`，或把 `CAUSEWAY_SINGBOX` 指向可用的 sing-box。

## macOS

- 普通用户启动界面；系统写操作通过 `sudo -A` 和 `causeway-askpass` 请求授权。
- `sing-box` 由 root helper 启动，日志在 `/usr/local/var/lib/causeway/dataplane.log`。
- 路径：
  - 配置：`/usr/local/etc/causeway/`
  - 状态：`/usr/local/var/lib/causeway/`
  - 运行配置：`/var/run/causeway/`
- TUN 使用 utun，需要 root；sing-box 可从 Homebrew 或官方 macOS 包安装。
- 当前不提供签名 `.app` / DMG；构建：

```bash
CGO_ENABLED=1 scripts/build-binary.sh dist/causeway-darwin
```

## 启动与停止

Linux 使用 systemd：

```bash
sudo systemctl enable --now causeway.service causewayd.service
```

Windows/macOS 由应用进程管理器启动数据面和守护进程；`apply` 会启动，应用“停止分流”会停止。关闭后不会在重启时自动启动，若需要开机自启，可后续用 Task Scheduler / launchd 包装 `causeway daemon` 或 `causeway apply`。

## 平台差异

- Linux 的 DNS 备份/恢复直接处理 `/etc/resolv.conf`。
- macOS 使用 `networksetup` 备份/恢复各网络服务的 DNS。
- Windows 使用 `Get-DnsClientServerAddress` / `Set-DnsClientServerAddress`。
- Windows/macOS 的 DROP 由 sing-box TUN 路由执行 reject，不依赖平台防火墙规则。
- 网络指纹：Linux 读取 `/proc/net/route` 和网卡 MAC；macOS 使用 `route`/`ifconfig`；Windows 使用 `route print`/`getmac`。
