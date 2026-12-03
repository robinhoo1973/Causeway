# 配置参考

主配置：`/etc/causeway/config.json`（0600）。所有字段由 GUI/TUI/Web 或 CLI 写入；也可以手工编辑后执行 `causeway test` 和 `causeway apply`。

## 节点

支持协议：

| 协议 | 分享链接 | 必需字段 |
|---|---|---|
| Trojan | `trojan://` | password, server, port, TLS |
| VLESS | `vless://` | uuid, TLS/Reality |
| VMess | `vmess://`（base64 JSON） | uuid, server, port |
| Shadowsocks | `ss://` | method, password |
| Hysteria2 | `hysteria2://` / `hy2://` | password, TLS |
| TUIC | `tuic://` | uuid, password, TLS |
| SOCKS | `socks5://` | server, port |
| HTTP | `http://` | server, port |

`ssr://` 不支持（sing-box 1.14 已移除 ShadowsocksR）。

示例：

```bash
sudo causeway import 'trojan://password@example.com:443?sni=example.com&type=ws&path=%2Fws#demo'
sudo causeway test
```

凭据在 `NodeView` 中掩码：界面不会展示已保存密码/UUID 明文。

已保存节点放在 `nodes` 数组，`node` 是当前活动节点：

```json
{
  "node": {"name": "HK-1", "protocol": "trojan", "server": "hk.example.com", "port": 443, "password": "..."},
  "nodes": [
    {"name": "HK-1", "protocol": "trojan", "server": "hk.example.com", "port": 443, "password": "..."},
    {"name": "JP-1", "protocol": "tuic", "server": "jp.example.com", "port": 443, "uuid": "...", "password": "..."}
  ]
}
```

切换：

```bash
sudo causeway nodes
sudo causeway use 'JP-1'
sudo causeway use 'JP-1' --apply
sudo causeway nodes import nodes.json
```

节点名称是库内唯一键；再次导入同名节点会更新原条目。旧配置只有 `node` 时，加载/保存会自动补入 `nodes`。

## 上游出口

```json
"upstream": {
  "mode": "auto",
  "type": "http",
  "host": "proxy.example.com",
  "port": 80,
  "username": "",
  "password": "",
  "probe_url": "http://proxy.example.com:80",
  "timeout_seconds": 3,
  "interval_seconds": 90
}
```

- `type`：`http` 或 `socks5`
- `mode`：`auto` / `always` / `direct`
- 公司模式下，上游同时用于 Trojan detour 和桥接探活。

## 分流

```json
"split": {
  "mode": "smart",
  "adblock": true,
  "policy": {
    "domains": {"proxy": [], "direct": [], "block": []},
    "ips": {"proxy": [], "direct": [], "block": []},
    "rule_sets": {"proxy": ["gfwlist"], "direct": ["chnlist"], "block": ["adlist"]}
  }
}
```

模式：

- `smart`：GFW / gfwlist 走代理，其余直连
- `overseas`：中国域名/IP 直连，其余代理
- `travel`：海外旅行，中国域名/IP 直连
- `global`：系统规则之外全部代理
- `direct`：系统规则之外全部直连

规则按“首个命中”生效；用户策略在系统规则之前合并。

## 网络桥接

```json
"bridge": {
  "policies": {
    "office": {...}, "home": {...}, "hotel": {...}, "unknown": {...}
  },
  "trusted": {"home": ["fingerprint"], "hotel": []}
}
```

模式策略字段：`exit`、`dns`、`unmatched`、`portal`、`portal_domains`、`pause_dns_before_auth`、`block_company_fallback`、`auto_trust`、`allow_override`、`fallback`。

默认：

- 公司：公司代理 + 公司 DNS
- 家庭：直连 + 国内 DNS；可自动信任指纹
- 酒店：门户认证，先放行门户域名再切直连 Trojan
- 未知：阻断 + 阻断 DNS（fail-closed）

## DNS

```json
"dns": {
  "enabled": true,
  "mode": "hijack",
  "tun_address": "172.19.0.1/30",
  "dns_address": "172.19.0.2",
  "domestic": {"tag":"domestic","type":"udp","address":"223.5.5.5","detour":"direct","enabled":true},
  "remote": {"tag":"remote","type":"https","address":"https://1.1.1.1/dns-query","detour":"proxy","enabled":true},
  "bootstrap": {"tag":"bootstrap","type":"udp","address":"223.5.5.5","detour":"direct","enabled":true},
  "strict_route": true,
  "fail_closed": true
}
```

实现要点：

- DNS server 的 `detour=direct` 会自动省略，避免 sing-box 1.14 启动失败。
- 显式 `dns_address` 时自动生成 `hijack-dns` 路由，优先于私有地址直连。
- 启用/应用时备份 `/etc/resolv.conf`；可用“恢复系统 DNS”还原。

## 数据源

```json
"sources": {
  "auto": true,
  "update_time": "04:00",
  "update_days": ["mon","tue","wed","thu","fri","sat","sun"],
  "sources": [
    {"category":"chnlist","name":"mirror-a","url":"https://...","enabled":true},
    {"category":"chnlist","name":"mirror-b","url":"https://...","enabled":true}
  ]
}
```

类别：`chnroute`、`chnroute6`、`chnlist`、`gfwlist`、`geoip`、`geosite`、`adlist`。

- 文本类别多 URL 会合并去重；输出 `<category>.json`。
- GeoIP/GeoSite 多 URL 是镜像，首个有效源生效。
- 合并结果未变化时不重写规则文件；来源状态为 `unchanged`。
- 失败的源保留旧规则，不会用空数据覆盖。

## 环境变量

| 变量 | 用途 |
|---|---|
| `CAUSEWAY_CONFIG_DIR` | 配置目录，默认 `/etc/causeway` |
| `CAUSEWAY_STATE_DIR` | 状态目录，默认 `/var/lib/causeway` |
| `CAUSEWAY_RUNTIME_DIR` | 运行目录，默认 `/run/causeway` |

| `CAUSEWAY_HELPER_CMD` | 测试/开发时覆盖特权 helper 命令，如 `sudo -n` |
| `CAUSEWAY_TITLEBAR` | `native` / `custom` |
| `CAUSEWAY_NATIVE_TITLEBAR` | `1` 强制原生标题栏 |

开发环境可将三个目录指向 `.dev/`，避免修改系统配置。
