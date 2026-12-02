# 版本与构建号

## 版本号

发布版本保存在仓库根目录的 `version.txt`，当前为 `0.1.0`。

- `scripts/build-binary.sh` 读取 `version.txt`。
- 可用 `VERSION=x.y.z` 临时覆盖。
- Git tag 建议使用 `v<version>`，例如 `v0.1.0`。

## 构建号

构建号默认：

```
YYYYMMDD-<7位提交SHA>
```

例如 `20261202-a2b349c`。无 git 元数据时使用 `YYYYMMDD-local`；也可通过 `BUILD_ID` 覆盖。

构建号注入位置：

- `internal/version.Build`
- `scripts/build-binary.sh` 的 `-ldflags`
- GUI 标题栏 / 状态栏
- TUI 顶栏
- Web 顶栏 LIVE 行
- `causeway version`

## 发布方式

参考 luci-app-causeway 的“发布版本 + 构建号分离”模式：

1. 修改 `version.txt`。
2. 提交并打 `v<version>` tag。
3. CI 按 tag 构建并上传 artifact。
4. 发布说明写清版本、构建号、数据面 sing-box 版本和兼容性。
5. 用户用包管理器安装/升级；Causeway 自身不自动覆盖正在运行的二进制。

`gh workflow run build.yml` 可手动触发一次编译；`push` / `pull_request` 也会触发 CI。
