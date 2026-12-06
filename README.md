<p align="center"><img src="docs/images/causeway-icon.png" width="96" alt="Causeway"></p>

# Causeway

Causeway 是一个面向桌面和小型网络环境的网络通路控制台：把节点、分流、DNS、规则源和不同网络场景统一到一个界面里，减少手工维护多套代理配置的成本。

它提供桌面 GUI、浏览器控制台和命令行三种入口；sing-box 数据面以 Go 库形式内置，部署时只有一个 `causeway` 二进制。

![Causeway 总览](docs/images/gui-overview.png)

## 适合谁

- 需要在公司代理、家庭网络、酒店网络之间切换的用户。
- 希望国内流量直连、海外流量走节点，并统一管理广告拦截的人。
- 需要把分流规则、GeoIP/GeoSite 和多个规则源集中维护的人。
- 希望在 Linux 桌面上用一个应用代替多份脚本和手工配置的人。

## 主要功能

### 一个界面管理整条通路

- **节点**：Trojan、VLESS、VMess、Shadowsocks、Hysteria2、TUIC、SOCKS、HTTP；保存多个节点后可一键切换。
- **分流**：智能分流、代理境外、海外旅行、全局代理、流量直连五种模式。
- **网络场景**：公司、家庭、酒店旅馆、未知网络四套策略。
- **LAN 网关**：Linux 上让 br-lan 客户端透明共享节点、分流与 DNS；默认关闭、fail-open。
- **DNS 接管**：本机接管 DNS，国内直连、海外走节点、广告域名拦截。
- **规则数据源**：同一类别的多个来源自动合并去重；内容没变化时不会反复改写规则。
- **诊断**：服务状态、运行日志、站点连通性、DNS 泄漏检查。

### 三种使用入口

- **桌面 GUI**：完整配置界面，主屏居中，支持拖动、最大化和边缘缩放；关闭时隐藏到系统托盘；托盘菜单提供显示、关于、帮助和退出。
- **Web 控制台**：`causeway web` 只监听本机回环地址，启动时打印带一次性访问令牌的链接；总览状态、节点库和常用操作已接入本机后端，其余卡片为样例数据。
- **命令行**：`causeway status / test / apply / import / use / lan / dns` 等子命令，适合 SSH、无图形环境和脚本。

![规则数据源](docs/images/gui-rules-sources.png)

## 网络场景

| 场景 | 默认策略 |
|---|---|
| 公司 | 优先使用公司代理；代理不可用时不静默回退 |
| 家庭 | 可信家庭网络直连；可配置为走节点 |
| 酒店旅馆 | 先完成门户认证，再切换直连节点 |
| 未知网络 | 默认阻断，避免把流量发到不可信网络；可手动覆盖 |

Causeway 会记录网络指纹。再次回到同一网络时，自动套用对应策略。

![网络桥接](docs/images/gui-bridge.png)

## 分流方式

- **智能分流**：GFW 和 gfwlist 域名走节点，其余直连。
- **代理境外**：中国域名/IP 直连，其余走节点。
- **海外旅行**：与代理境外类似，适合境外网络环境。
- **全局代理**：系统规则之外全部走节点。
- **流量直连**：系统规则之外全部直连。

用户规则分为代理、直连、拦截三组，可以按域名、IP 或规则集添加；同一个请求按“第一个命中”生效。

## DNS 接管

启用后，Causeway 用本机 TUN 接管系统 DNS：

- 国内域名使用国内 DNS。
- 海外域名通过节点解析，减少污染和泄漏。
- 广告域名直接拦截。
- 停止或关闭接管后可以恢复系统原来的 DNS 设置。
- 内置 DNS 泄漏检查，便于确认接管是否真正生效。

## 规则数据源

支持 `chnroute`、`chnroute6`、`chnlist`、`gfwlist`、`GeoIP`、`GeoSite`、`adlist`。

同一类别可以配置多个来源：

- 多个来源会合并、去重后生成一份规则。
- GeoIP/GeoSite 可以使用多个镜像，自动选择可用源。
- 来源内容没有变化时不会重复改写规则文件。
- 某个来源暂时不可用时保留已有规则，不会用空数据覆盖。

## 安装

Debian / arm64 安装包：

```bash
sudo dpkg -i causeway_0.4.6_arm64.deb
```

首次配置：

```bash
sudo causeway import 'trojan://password@host:443?sni=example.com'
sudo causeway test
sudo systemctl enable --now causeway.service causewayd.service
```

然后打开桌面应用 **Causeway**，或运行：

```bash
sudo causeway nodes
sudo causeway use '节点名称' --apply
causeway gui
causeway web 127.0.0.1:8787
```

从源码安装、依赖和卸载说明见 [安装文档](docs/INSTALL.md)。

## 使用方式

- 打开 GUI 后，在 **节点配置** 导入或编辑节点，先执行测试再保存。
- 在 **分流规则** 选择模式和用户规则，保存后应用。
- 在 **DNS 接管** 启用 DNS，并检查泄漏状态。
- 在 **网络桥接** 为不同网络设置出口、DNS 和回退策略。
- 在 **总览** 查看服务状态和各站点连通性。
- 遇到问题时打开 **诊断日志** 查看真实服务日志。

没有图形会话（例如 SSH）时，直接使用命令行；需要界面时在目标机先 `sudo -v` 缓存凭据，再运行 `causeway web --no-browser`，然后在本机执行 `ssh -L 8787:127.0.0.1:8787 <目标机>` 并打开终端打印的链接（本地端口需与远端一致，否则 Host 校验会拒绝请求）。

![Web 控制台](docs/images/web-dashboard.png)

## 权限与安全

- GUI、Web 可以用普通用户启动，不需要整窗 admin/root。
- 需要系统级操作时，Causeway 会单独请求授权；密码只交给系统提权工具，不写入配置或日志。
- 节点密码、UUID 等敏感信息不会在界面中明文展示。
- 配置和状态保存在本机；Web 控制台默认只监听 `127.0.0.1`，并要求启动时生成的访问令牌，监听非回环地址必须显式加 `--insecure-listen`。

## 当前支持情况

| 平台 | 当前状态 |
|---|---|
| Linux | GUI / Web / CLI 和单二进制内嵌数据面可用，已完成端到端验证 |
| Windows | GUI / Web / CLI 和单二进制内嵌数据面适配，需要管理员/UAC；尚未提供签名安装包 |
| macOS | GUI / Web / CLI 和单二进制内嵌数据面适配，需要 sudo 授权；尚未提供签名应用包 |

Windows/macOS 使用内嵌 sing-box TUN，首次启动需要管理员权限；发布物均为单个可执行文件。平台细节、构建方式和真机验收步骤见 [平台支持](docs/PLATFORMS.md)。

sing-box 1.14 已移除 ShadowsocksR，因此不支持 `ssr://` 链接。

## 更多文档

- [安装、升级与卸载](docs/INSTALL.md)
- [配置参考](docs/CONFIGURATION.md)
- [架构与权限模型](docs/ARCHITECTURE.md)
- [平台支持](docs/PLATFORMS.md)
- [LAN 网关](docs/LAN-GATEWAY.md)
- [版本与发布](docs/VERSIONING.md)
- [测试与验证](docs/TESTING.md)
- [功能引导](docs/TOUR.md)
- [安全说明](SECURITY.md)
- [变更记录](CHANGELOG.md)

## License

GPL-3.0，见 [LICENSE](LICENSE)。sing-box 以 Go 库形式内嵌，许可与署名见 [NOTICE.md](NOTICE.md)。
