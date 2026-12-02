# 安装与卸载

## 依赖

### 构建依赖（Debian / Ubuntu / Armbian）

```bash
sudo apt update
sudo apt install -y git curl ca-certificates \
  golang-1.24-go gcc pkg-config \
  libgl1-mesa-dev libx11-dev libxcursor-dev libxrandr-dev \
  libxinerama-dev libxi-dev libxkbcommon-dev libxxf86vm-dev
```

Go 1.24.4 或兼容版本。`GOTOOLCHAIN=local` 用于禁止自动切换工具链。

### 运行依赖

- `sing-box` 1.14.x（arm64 deb 已内置）
- `systemd`
- `sudo` 或 `pkexec`
- 桌面运行需要 X11/Wayland 图形会话；TUN 需要 root 和 `/dev/net/tun`

## 构建

```bash
scripts/build-binary.sh dist/causeway
GOTOOLCHAIN=local go test ./...
```

`version.txt` 保存版本号；`scripts/build-binary.sh` 读取它并注入 `BUILD_ID`（默认 `YYYYMMDD-短提交SHA`）。可在 GUI/TUI/Web 标题区和 `causeway version` 查看。

### arm64 deb

先在目标架构准备 sing-box：

```bash
scripts/build-deb.sh arm64 /path/to/sing-box-arm64
```

产物：

```
dist/causeway_0.1.0_arm64.deb
```

包内文件：

- `/usr/bin/causeway`
- `/usr/bin/causeway-gui`
- `/usr/bin/causeway-askpass -> causeway`
- `/usr/lib/causeway/bin/sing-box`
- `/usr/lib/systemd/system/causeway.service`
- `/usr/lib/systemd/system/causewayd.service`
- `/usr/share/applications/causeway.desktop`

## 安装

```bash
sudo dpkg -i dist/causeway_0.1.0_arm64.deb
```

首次配置：

```bash
sudo causeway import 'trojan://password@host:443?sni=example.com'
sudo causeway test
sudo systemctl enable --now causeway.service causewayd.service
```

服务启动后检查：

```bash
systemctl status causeway.service
ss -ltnp | grep 2080
curl -x http://127.0.0.1:2080 -I https://www.google.com/generate_204
sudo causeway status
```

> 如果系统里存在遗留的 `/etc/init.d/causeway`，`systemctl enable causeway.service` 可能走 SysV 兼容逻辑并失败。请使用完整路径：
> ```bash
> sudo systemctl enable /usr/lib/systemd/system/causeway.service \
>   /usr/lib/systemd/system/causewayd.service
> ```

## 普通用户启动

```bash
causeway gui
causeway tui
causeway web 127.0.0.1:8787
```

需要系统级写操作时：

- 有图形会话：`sudo -A` 启动 Fyne askpass 密码框。
- sudo 免密：直接执行，不弹框。
- 无图形会话（SSH）：先 `sudo -v` 缓存凭据，或 `sudo causeway tui`。

CLI 写命令本身仍需要 root：

```bash
sudo causeway import ...
sudo causeway apply
sudo causeway sources
```

## 从源码安装

```bash
sudo scripts/install.sh
sudo scripts/install.sh --switch   # 停用旧代理服务并启动 Causeway
```

安装脚本会备份旧配置；切换前确认网络可达。

## 卸载

```bash
sudo systemctl disable --now causeway.service causewayd.service
sudo dpkg -r causeway
```

## 故障排查

```bash
journalctl -u causeway.service -n 100 --no-pager
causeway status
causeway test
sudo causeway runtime
```

常见问题：

- `needs root`：CLI 写操作前加 `sudo`；GUI/TUI/Web 需要可用的 sudo/pkexec。
- `XDG_RUNTIME_DIR is invalid`：不要用 `sudo causeway gui`；用普通用户启动，让 askpass 提权。
- `start dns/udp[bootstrap]: detour to an empty direct outbound`：不要给 DNS server 设置 `detour=direct`；当前版本已自动省略。
- TUN 启动但 DNS 回环：检查运行配置中是否存在 `172.19.0.2/32 -> hijack-dns` 且位于私有地址规则之前。
- DNS 未恢复：界面 DNS 页“恢复系统 DNS”，或调用 helper `dns.restore`。
