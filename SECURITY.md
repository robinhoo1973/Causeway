# Security Policy

## Reporting

请通过 GitHub Security Advisory 私下报告漏洞，不要在公开 issue 中粘贴节点密码、UUID、订阅链接或可复现的真实网络配置。

## 设计边界

- 配置目录 `/etc/causeway` 权限 `0700`，`config.json` 权限 `0600`；写入时持有跨进程文件锁（`config.lock`），并且总是基于磁盘上的最新配置修改。
- Windows 的 `%ProgramData%\Causeway` 目录只允许 SYSTEM 与 Administrators 访问。
- GUI/Web 以普通用户运行；系统级写操作由 root helper 执行。
- helper 通过 stdin/stdout JSON-line 通信，不监听网络端口。
- `sudo -A` 使用 `/usr/bin/causeway-askpass`；密码只输出给 sudo，不写配置或日志。
- `pkexec` 作为无 sudo 环境的回退。
- `causeway.service` 仅运行 data plane；`NoNewPrivileges=true`，仅允许 `/dev/net/tun`。

## Web 控制台

`causeway web` 背后是 root helper，因此按“本机上的其他网页和其他用户都不可信”设计：

- 默认只监听回环地址；监听其他地址必须显式加 `--insecure-listen`，这会把能修改系统网络的接口暴露给可达的网络，只应在可信网络中临时使用。
- 每次启动生成 256 位随机访问令牌；所有 `/api/` 请求必须带 `X-Causeway-Token`，比较使用常量时间。令牌只出现在终端打印的链接片段（`#token=`）里，页面读取后保存在 sessionStorage 并从地址栏移除。
- 打开浏览器时使用权限 0600 的临时重定向文件（参考 Jupyter 的 `use_redirect_file`），令牌不会出现在浏览器进程参数中；退出时删除该文件。
- 校验 Host 头（防 DNS rebinding），用 Go `CrossOriginProtection` 拒绝跨源写请求，写接口只接受 `application/json`，请求体上限 64 KB。
- 页面禁止被嵌入（CSP `frame-ancestors 'none'`、`X-Frame-Options: DENY`），响应带 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`。
- 状态接口中的节点凭据与上游代理密码都以 `***` 显示。
- 远程维护请用 SSH 端口转发（`ssh -L 8787:127.0.0.1:8787 <host>`），不要使用 `--insecure-listen`。

## 敏感数据

不要提交：

- 真实节点服务器地址、SNI、密码、UUID
- 订阅 URL、订阅 token
- `/etc/causeway/config.json`、`/var/lib/causeway/` 下的状态
- 含上述内容的 GUI/Web 截图

示例和测试统一使用 `example.com`、`example.net`、`192.0.2.0/24` 等保留地址。

## 依赖

运行期内嵌 sing-box 1.14.6，不会调用系统安装的 sing-box。升级依赖前应执行完整测试套件与端到端连通性测试。
