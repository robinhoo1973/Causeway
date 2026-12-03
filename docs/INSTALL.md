# 安装与卸载

## 依赖

### 构建依赖（Debian / Ubuntu / Armbian）

```bash
sudo apt update
sudo apt install -y git curl ca-certificates \
  golang-1.26-go gcc pkg-config \
  libgl1-mesa-dev libx11-dev libxcursor-dev libxrandr-dev \
  libxinerama-dev libxi-dev libxkbcommon-dev libxxf86vm-dev
```

Go 1.26 或兼容版本。`scripts/build-binary.sh` 默认使用 `GOTOOLCHAIN=auto`，需要时会自动下载匹配工具链。

### 运行依赖

- sing-box 1.14.6 已编译进 `causeway`，不需要单独安装
- `systemd`
- `sudo` 或 `pkexec`
- 桌面运行需要 X11/Wayland 图形会话；TUN 需要 root 和 `/dev/net/tun`

## 构建

```bash
scripts/build-binary.sh dist/causeway
go test ./...
```

`version.txt` 保存版本号；`scripts/build-binary.sh` 读取它并注入 `BUILD_ID`（默认 `YYYYMMDD-短提交SHA`）。可在 GUI/TUI/Web 标题区和 `causeway version` 查看。

### arm64 deb

在 arm64 主机（或带完整 arm64 GUI 库的构建容器）中执行：

```bash
CGO_ENABLED=1 scripts/build-binary.sh dist/causeway-arm64
scripts/build-deb.sh arm64
```

产物：

```
dist/causeway_0.4.0_arm64.deb
```

包内文件：

- `/usr/bin/causeway`
- `/usr/bin/causeway-gui`
- `/usr/bin/causeway-askpass -> causeway`
- `/usr/lib/systemd/system/causeway.service`
- `/usr/lib/systemd/system/causewayd.service`
- `/usr/share/applications/causeway.desktop`

## 安装

```bash
sudo dpkg -i dist/causeway_0.4.0_arm64.deb
```

首次配置：

```bash
sudo causeway import 'trojan://password@host:443?sni=example.com'
sudo causeway nodes
sudo causeway test
sudo systemctl enable --now causeway.service causewayd.service
```

多个节点会保存在节点库中，切换后应用：

```bash
sudo causeway use '节点名称'
sudo causeway use '节点名称' --apply
```

### 从 Passwall 迁移节点

在能同时访问 OpenWrt 和本仓库的机器上执行：

```bash
ssh root@192.168.20.1 'uci -q show passwall' | \
  python3 scripts/migrate-passwall.py > /tmp/passwall-nodes.json
chmod 600 /tmp/passwall-nodes.json
scp /tmp/passwall-nodes.json user@host:/tmp/
ssh user@host 'sudo causeway nodes import /tmp/passwall-nodes.json; rm -f /tmp/passwall-nodes.json'
```

输出文件包含节点凭据；导入后删除。SSR 节点无法迁移，sing-box 1.14 已移除 ShadowsocksR。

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
- 数据面启动失败：运行 `sudo causeway dataplane` 查看内嵌 sing-box 的启动错误；该命令读取 `/run/causeway/config.json`。
- TUN 启动但 DNS 回环：检查运行配置中是否存在 `172.19.0.2/32 -> hijack-dns` 且位于私有地址规则之前。
- DNS 未恢复：界面 DNS 页“恢复系统 DNS”，或调用 helper `dns.restore`。
