# 版本与构建号

## 版本号

发布版本保存在仓库根目录的 `version.txt`，当前为 `0.4.5`。

- `scripts/build-binary.sh` 读取 `version.txt`。
- 可用 `VERSION=x.y.z` 临时覆盖。
- Git tag 建议使用 `v<version>`，例如 `v0.4.5`。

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
2. push 到 master 只运行普通 CI，不自动发布。
3. 推送 `v<version>-r<build>` tag，或手动运行 release workflow，才构建 Linux/macOS/Windows 原生二进制并创建 GitHub Release。
4. release 包含 `MANIFEST.json`、`SHA256SUMS` 和三个平台二进制；发布前先创建 draft，校验远端资产后再公开。
5. 用户从 GitHub Release 下载二进制；Causeway 自身不自动覆盖正在运行的二进制。

示例：

```bash
git tag v0.4.5-r1
git push origin v0.4.5-r1
# 或
gh workflow run release.yml --ref master
```
