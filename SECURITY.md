# Security Policy

## Reporting

请通过 GitHub Security Advisory 私下报告漏洞，不要在公开 issue 中粘贴节点密码、UUID、订阅链接或可复现的真实网络配置。

## 设计边界

- 配置目录 `/etc/causeway` 权限 `0700`，`config.json` 权限 `0600`。
- GUI/TUI/Web 以普通用户运行；系统级写操作由 root helper 执行。
- helper 通过 stdin/stdout JSON-line 通信，不监听网络端口。
- `sudo -A` 使用 `/usr/bin/causeway-askpass`；密码只输出给 sudo，不写配置或日志。
- `pkexec` 作为无 sudo 环境的回退。
- `causeway.service` 仅运行 data plane；`NoNewPrivileges=true`，仅允许 `/dev/net/tun`。

## 敏感数据

不要提交：

- 真实节点服务器地址、SNI、密码、UUID
- 订阅 URL、订阅 token
- `/etc/causeway/config.json`、`/var/lib/causeway/` 下的状态
- 含上述内容的 GUI/TUI 截图

示例和测试统一使用 `example.com`、`example.net`、`192.0.2.0/24` 等保留地址。

## 依赖

运行时调用系统 `sing-box`。打包版固定 sing-box 1.14.6；升级前应执行 `sing-box check` 与端到端连通性测试。
