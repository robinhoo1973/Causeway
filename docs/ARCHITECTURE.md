# 架构与权限模型

Causeway 由一个 Go 应用二进制（内含 sing-box 数据面）、两个 systemd 单元和若干本地配置/状态文件组成。

## 组件

```
cmd/causeway
  ├─ gui / web             用户界面
  ├─ status/test/apply     CLI 运维入口
  ├─ helper                 root JSON-line 后端
  └─ askpass                sudo -A 密码窗口

internal/core               配置模型、URL 解析、sing-box 配置生成
internal/dataplane          内嵌 sing-box 启动、检查与 Geo 数据导出
internal/langateway         Linux LAN 转发标记、策略路由与清理
internal/app                Service、Backend、Remote、数据源、DNS、网络探测
internal/gui                Fyne 桌面界面
internal/webui              内嵌 Web 控制台与本地 API
packaging/                  deb / systemd / desktop 文件
scripts/                    构建、安装和打包脚本
```

## 权限模型

CLI 写命令和 helper 需要 root。GUI、Web 可以用普通用户启动：

1. 非 root 进程创建 `Remote` Backend。
2. `Remote` 启动 `sudo -A <causeway> helper`，设置 `SUDO_ASKPASS=/usr/bin/causeway-askpass`；如果 sudo 不可用则回退 `pkexec`。
3. askpass 是同一二进制的 argv[0] 分支（`causeway-askpass`），只显示密码框，把密码写到 stdout 交给 sudo。
4. helper 以 root 运行，读取 stdin 的 JSON-line 请求 `{"id":n,"method":...,"params":...}`，在 stdout 返回带相同 `id` 的 `{"id":n,"ok":...,"result":...}`。只读请求并行处理（最多 8 个），修改状态的请求（保存、应用、停止/重启、恢复 DNS 等）按到达顺序串行执行，因此响应可能乱序，由客户端按 `id` 匹配。
5. `Remote` 为每个请求设置超时（默认 2 分钟，数据源更新 11 分钟）；helper 退出后后续请求立即失败并附带 helper 的 stderr 末尾，界面显示“特权后端不可用”而不是空白配置。
6. 所有系统级写操作由 helper 完成；UI 进程不持有 root 权限。

curl/日志/配置中不会记录 askpass 密码。sudo 免密时不会弹出 askpass；授权取消时 Remote 启动握手失败并返回错误。

## 数据面

`causeway.service` 执行：

```
/usr/bin/causeway lan cleanup
/usr/bin/causeway runtime
/usr/bin/causeway dataplane
/usr/bin/causeway lan apply
```

LAN 网关启用时，`lan apply` 安装 nft mark、ip rule 和独立路由表；`lan cleanup` 在停止/启动前清理。

运行配置包含：

- mixed inbound：`127.0.0.1:2080`
- DNS 接管启用时增加 TUN inbound：`172.19.0.1/30`，`dns_mode: hijack`
- 节点 outbound（trojan/vless/vmess/ss/hysteria2/tuic/socks/http）
- 网络模式对应的 direct / 上游 HTTP / Trojan 出口策略
- rule-set：本地合并的 chnroute、chnroute6、chnlist、gfwlist、adlist，以及 Geo 导出的 geosite/geoip 规则

`causewayd.service` 定期重新探测网络并重写运行配置；网络模式变化时仅在服务已 active/activating 时重启数据面。

## 网络模式

Linux 读取默认路由、网卡 MAC，生成 SHA256 指纹，写入 `/var/lib/causeway/network.json`。模式：

- 公司：公司代理可达；可走上游 HTTP/SOCKS
- 家庭：可信指纹；默认直连，可改为代理
- 酒店：门户认证；先放行门户域名，再切直连 Trojan
- 未知：默认阻断，fail-closed；固定放在 UI 最右

## DNS 接管

启用 DNS 后：

1. `Apply` 备份 `/etc/resolv.conf`。
2. sing-box TUN 通过 `dns_mode: hijack` 接管 DNS；显式设置 `dns_address=172.19.0.2` 时额外生成：
   `ip_cidr: ["172.19.0.2/32"] -> action: "hijack-dns"`，并且该规则必须排在私有地址直连规则之前。
3. DNS server 的 `detour=direct` 会被省略；sing-box 1.14 不接受 DNS detour 指向空 direct outbound。
4. 停止服务后可用 `causeway dns restore` 或界面“恢复系统 DNS”还原；恢复成功后删除备份，下次接管时重新备份当时的设置。
5. Windows/macOS 不修改系统 DNS 设置，只依赖 TUN 劫持进入隧道的 53 端口查询；泄漏测试把“系统 DNS 指向 TUN”标为“未验证”。

## 规则数据源

每个类别可以有多个 URL：

- 文本类别（chnroute/chnroute6/chnlist/gfwlist/adlist）：全部下载，按类别解析、去重、排序、合并成一个 `<category>.json` rule-set。
- GeoIP/GeoSite：多个 URL 作为镜像，首个有效数据库生效；数据库字节未变化时跳过导出。
- 合并结果与现有 rule-set 字节一致时不写入，来源标记 `unchanged`，避免无意义磁盘写。
- 同类来源有失败时保留上一版 rule-set，成功的来源标记 `held`；只有在没有旧 rule-set 时才发布不完整的合并结果并标记 `partial`。不会用空数据或缩水的数据覆盖已有规则。

## 文件布局

| 路径 | 用途 |
|---|---|
| `/etc/causeway/config.json` | 0600 主配置 |
| `/var/lib/causeway/` | 状态、备份、规则集、Geo 数据库 |
| `/var/lib/causeway/rulesets/` | sing-box local rule-set JSON |
| `/var/lib/causeway/geo/` | GeoIP/GeoSite 数据库 |
| `/run/causeway/config.json` | 运行配置 |
| `/etc/resolv.conf` | 启用 DNS 接管时备份/恢复目标 |

## Windows / macOS 数据面

Windows 与 macOS 没有 systemd。helper/管理员进程启动 `causeway dataplane` 子进程，PID 与日志写入状态目录；`Apply` 启动/重启子进程和 `causewayd`。重启数据面只结束 dataplane 进程（causewayd 因网络变化重启数据面时不会结束自身）；用户触发的“停止分流”同时结束 dataplane 与 causewayd。DNS 备份分别使用 `networksetup` 与 PowerShell `Get-DnsClientServerAddress`；网络指纹使用 `route`/`ifconfig` 与 `route print`/`getmac`。

## 失败处理

- 唯一写路径：持有跨进程文件锁（`config.lock`，flock / LockFileEx）→ 读取磁盘上的最新配置 → 修改 → 校验 → 临时文件 + fsync/rename 原子写入。各进程不再用自己的旧副本覆盖彼此的修改。
- `config.json` 不可读或 JSON 损坏时保留最后一次可用配置，拒绝写入和生成运行配置；`ExecStartPre=causeway runtime` 因此失败，服务不会用损坏的配置启动。修复，或从 `/var/lib/causeway/backups/` 中每次「应用」成功预检后保存的配置快照恢复后即可继续。
- 节点/源更新失败保留旧配置与旧规则。
- `Apply` 与重启服务前先用内嵌 sing-box 在临时目录预检运行配置；预检失败时不替换运行配置、不重启数据面。
- 服务失败可通过 `journalctl -u causeway.service` 与诊断页查看现场。
