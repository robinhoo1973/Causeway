# Causeway LAN 网关

状态：已实现（Linux MVP，Causeway 0.4.5）  
适用设备：NanoPi R5S（NetworkManager WAN/LAN、br-lan、dnsmasq、nftables）  
实现范围：Linux 完整支持；Windows/macOS 保留配置和状态接口，但规则安装返回“仅支持 Linux”。

## 1. 目标

让 `br-lan` 等 LAN 接口的客户端透明使用 Causeway 的节点、分流和 DNS：

- 客户端只把默认网关指向路由器，不需要设置 HTTP/SOCKS 代理。
- LAN 网关复用 Causeway 已有 TUN、分流规则、节点库和 DNS 接管。
- 不接管 DHCP、WAN、热点和宿主防火墙。
- 默认关闭、默认 fail-open；Causeway 停止或异常时 LAN 回到宿主的直连 NAT。
- 不把本机 mixed 端口 `127.0.0.1:2080` 暴露到 LAN。

## 2. 配置

新增顶层配置块，旧配置加载时自动补默认值：

```json
{
  "lan_gateway": {
    "enabled": false,
    "interfaces": ["br-lan"],
    "cidrs": ["192.168.50.0/24"],
    "bypass_cidrs": [
      "192.168.0.0/16",
      "10.0.0.0/8",
      "172.16.0.0/12",
      "169.254.0.0/16",
      "224.0.0.0/4",
      "240.0.0.0/4"
    ],
    "nat": "external",
    "dns": {
      "mode": "external",
      "endpoint": "172.19.0.2",
      "port": 53
    },
    "fail_mode": "open",
    "ipv6": false,
    "allow_proxy_port": false
  }
}
```

字段：

| 字段 | 说明 |
|---|---|
| `enabled` | 总开关，默认 false |
| `interfaces` | 只接受明确列出的 LAN 接口，默认 `br-lan`；只能选择有 IPv4、非默认路由、非 TUN/VPN 的接口 |
| `cidrs` | 允许进入代理的 LAN 源地址 |
| `bypass_cidrs` | 目的地址属于这些网段时直连，不标记进 TUN |
| `nat` | `external`（默认，宿主已有 NAT）、`auto`（Causeway 加 masquerade）、`none` |
| `dns.mode` | 当前仅 `external`；`listen` 未实现 |
| `dns.endpoint` | 暴露给宿主 DNS 转发器的 endpoint，默认 `172.19.0.2:53` |
| `fail_mode` | `open`（清理规则回直连）或 `closed`（清理后阻断 LAN 转发） |
| `ipv6` | 保留字段；当前 IPv6 转发未代理、未主动阻断，见限制 |
| `allow_proxy_port` | 保留字段；当前不开放 2080 到 LAN |

LAN 网关要求 DNS 接管开启且模式为 `hijack`，否则没有 TUN，`lan enable` 会被拒绝。

## 3. CLI

```bash
sudo causeway lan enable \
  --interface br-lan \
  --cidr 192.168.50.0/24 \
  --nat external \
  --fail-open

sudo causeway lan status
sudo causeway lan status --json
sudo causeway lan interfaces
sudo causeway lan disable
```

`causeway lan interfaces` 只列出适合做 LAN 网关的接口：有 IPv4 地址、不是默认路由出口、不是 TUN/VPN/容器虚拟接口。GUI 的下拉框使用同一份候选列表，WAN 接口不会出现在其中。

运维/集成命令：

```bash
sudo causeway lan apply     # 安装当前配置的规则（systemd ExecStartPost 使用）
sudo causeway lan cleanup   # 幂等清理规则（ExecStartPre/ExecStopPost 使用）
```

`status --json` 示例：

```json
{
  "enabled": true,
  "healthy": true,
  "interfaces": ["br-lan"],
  "cidrs": ["192.168.50.0/24"],
  "bypass_cidrs": ["192.168.0.0/16", "10.0.0.0/8", "172.16.0.0/12"],
  "tun": "tun0",
  "dns_endpoint": "172.19.0.2:53",
  "nat": "external",
  "fail_mode": "open",
  "allow_proxy_port": false,
  "rules_installed": true,
  "ip_forward": true
}
```

健康判定：配置启用、TUN 存在、nft/ip 规则存在、节点已配置、`causeway.service` 运行。

## 4. 数据面实现

不新开第二个 TUN。使用现有 sing-box TUN（通常 `tun0`）：

```text
nft table inet causeway_lan
  chain prerouting (priority mangle)
    iifname "br-lan"
    ip saddr 192.168.50.0/24
    ip daddr != 私有/bypass 集合
    meta mark set 0x1

  chain forward (priority filter)
    meta mark 0x1 accept

ip rule add fwmark 0x1 lookup 1001 pref 100
ip route add default dev tun0 table 1001
```

说明：

- 使用 mark `0x1` 和表 `1001`，与 sing-box 自身的 fwmark/表 2022 隔离。
- 使用独立表号 `1001`（草稿中的 100 容易被宿主策略路由占用）。
- LAN-to-LAN、访问路由器自身、`bypass_cidrs` 不标记，走宿主 main 表。
- 宿主的 `filter_forward` 规则仍保留；Causeway 只接受带 mark 的转发流。
- `nat=external` 不修改宿主 NAT；NanoPi 的 NetworkManager shared 已有 `nm-shared-br-lan` masquerade。
- `nat=auto` 在 `table ip causeway_lan_nat` 中对 LAN 源地址、出 `tun0` 做 masquerade。默认不使用，避免双重 NAT。
- 启用时写 `/proc/sys/net/ipv4/ip_forward=1`。

## 5. DNS

当前是 `external` 模式：

- Causeway 不抢占 53 端口，不停止宿主 dnsmasq。
- Causeway 暴露 `172.19.0.2:53`，由宿主 dnsmasq/NetworkManager 在健康时条件转发。
- Causeway 停止或 unhealthy 时，宿主必须移除该上游，恢复默认 DNS。
- `dns.mode=listen`（在 LAN 地址直接监听 53）尚未实现。

参考 dnsmasq drop-in（只在 Causeway healthy 时加载）：

```conf
# /etc/NetworkManager/dnsmasq-shared.d/causeway.conf
server=172.19.0.2#53
```

宿主守护逻辑应在 `causeway lan status --json` 不满足 `enabled && healthy` 时删除该 drop-in 并重载 LAN 连接。

## 6. 生命周期

`packaging/systemd/causeway.service` 已加入：

```ini
ExecStartPre=-/usr/bin/causeway lan cleanup
ExecStartPre=/usr/bin/causeway runtime
ExecStartPost=-/usr/bin/causeway lan apply
ExecStopPost=-/usr/bin/causeway lan cleanup
ExecStart=/usr/bin/causeway dataplane
```

- 启动前清理旧规则，避免崩溃残留。
- 数据面启动后等待 TUN（最多 15 秒）并安装规则；失败不阻止数据面本身运行，只让 LAN 状态 unhealthy。
- 停止时清理 nft 表、ip rule、表 1001 路由。
- `fail_mode=closed` 时，停止后保留 `inet causeway_lan_guard` 转发 drop 表，阻断 LAN 出网。
- 重启后不会重复添加规则；清理和安装均幂等。

## 7. 界面

- GUI 新增“LAN 网关”页：状态、系统接口下拉、CIDR、NAT、失败模式、DNS endpoint、启用/保存。
- TUI 新增 LAN 页（键 `8` 进入，`e` 启用、`d` 关闭）；总页数从 7 变为 8。
- Web 暴露 `/api/lan/save`；状态在 `/api/status` 的 `lan_gateway` 字段。
- Windows/macOS GUI 也能看到页面和状态，但启用会收到“仅支持 Linux”的错误。

## 8. 平台支持

| 平台 | 状态 |
|---|---|
| Linux | 完整 MVP：nftables + 策略路由 + systemd 生命周期 |
| Windows | 配置/状态保留，规则安装不支持 |
| macOS | 配置/状态保留，规则安装不支持 |

本次按“至少 Linux”要求交付，Linux 已用网络命名空间客户端验证。

## 9. 测试记录（NanoPi R5S，0.4.5）

在 Pi 上用隔离配置和本机 HTTP 节点测试，未写入生产节点：

- 创建 `lanprobe` netns，veth 接入 `br-lan`，客户端 `192.168.50.200/24`，默认网关 `192.168.50.1`。
- `ping 192.168.50.1`：通，说明 LAN-to-LAN/访问路由器未被劫持。
- LAN 客户端访问外部 HTTPS：HTTP 200，请求路径为 LAN → br-lan → mark 0x1 → 表 1001 → tun0 → 节点。
- LAN 客户端向 `172.19.0.2:53` 发 DNS 查询：返回 `rcode 0`，DNS 接管可用。
- `fail_mode=closed` 清理后：`inet causeway_lan_guard` 生效，LAN 客户端外部请求返回 000。
- 关闭/清理后：`nft list tables` 无 `causeway_lan*`，`ip rule` 无 fwmark 0x1，表 1001 无路由，tun0 消失，LAN 恢复直连。
- 生产机测试后已恢复：临时 netns/veth 删除、br-lan 恢复 down、Causeway 服务停止、生产配置节点仍为空。

## 10. 限制与后续

- IPv6 尚未代理或主动阻断；启用 LAN 网关时仍可能通过 IPv6 直连泄漏。第二阶段处理。
- `dns.mode=listen` 未实现；当前依赖宿主 DNS 转发器。
- 不实现 DHCP、WAN 拨号、热点管理。
- `nat=external` 依赖宿主已有 masquerade；裸 Linux 可用 `nat=auto`，但需避免双重 NAT。
- 只支持 Linux nftables；Windows/macOS 无策略路由实现。
- 接口重命名或 br-lan 重建后需要重启服务/重新 apply；status 会显示 unhealthy。
- `allow_proxy_port` 当前不生效，2080 继续只监听回环。
