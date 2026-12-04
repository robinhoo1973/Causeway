# Contributing

## 开发环境

```bash
sudo apt install gcc pkg-config libgl1-mesa-dev libx11-dev libxcursor-dev \
  libxrandr-dev libxinerama-dev libxi-dev libxkbcommon-dev libxxf86vm-dev
GOTOOLCHAIN=local go build ./...
GOTOOLCHAIN=local go test ./...
```

GUI/Web 可以在普通用户下启动；系统级写操作通过 helper 完成。

## 代码约定

- Go 代码使用 `gofmt`。
- 一个提交只表达一个意图；修复应尽量落在一个文件、一个方法/函数内。
- 需要改变函数签名时才同步修改调用点。
- 不把测试/文档改动混入原子修复；新增行为应同时补测试。
- 不提交凭据、真实节点、订阅 URL 或含敏感数据的截图。

## 提交前检查

```bash
GOTOOLCHAIN=local gofmt -w cmd internal
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go build ./...
```

涉及 DNS/TUN、数据源或服务生命周期的改动，需在隔离配置目录下测试，并至少验证：

- `causeway test`
- `causeway apply`（在目标机）
- 本地代理 `127.0.0.1:2080`
- TUN 直连与 DNS 恢复

## CI

`.github/workflows/ci.yml` 会在 push / PR / 手动 dispatch 时构建并运行测试。arm64 deb 在目标架构按 `docs/INSTALL.md` 构建。
