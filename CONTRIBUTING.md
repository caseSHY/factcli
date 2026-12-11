# 贡献指南

感谢参与 factcli！这是一个追求“确定性、可判定、零格式损失”的小型 CLI 工具，
提交前请先阅读本指南与 [`docs/TASK.md`](docs/TASK.md)。

## 环境

- Go 1.22+（仅标准库，不引入第三方依赖）。
- macOS / Linux（amd64、arm64）。Windows 暂不在发布范围。
- `git` 仅用于测试与 `--require-clean`。

## 本地开发流程

```sh
make vet        # go vet ./...
make test       # 单元测试 + testdata 黄金用例
make race       # 竞态检测
make fuzz       # JSON5/定位器模糊测试（各 10s）
make cover      # 覆盖率
make bench      # 复杂度/性能基线（check 与定位器）
make facts-check # 校验本仓库文档事实一致性
make facts-sync  # 按 facts.json5 同步文档/版本源
make arch       # 内部包依赖方向核查
make build      # dist/facts
make cross      # 四平台交叉编译
make verify     # 校验版本注入
```

黄金用例结构：`testdata/<case>/input`、`cmd`、`want.exit`、可选 `want.stdout`、
`want.stderr`、`want/`（sync 后的完整文件树）、可选 `git/`（先初始化 git 仓库并提交输入）
与 `pre/`（git 提交后再覆盖的文件）。新增行为必须同时新增用例。

## 分支与提交

- 从 `main` 切出：`fix/<主题>`、`feat/<主题>`、`docs/<主题>`。
- 一个逻辑变更一个提交；提交信息使用
  `fix(scope): 摘要` / `feat(scope): 摘要` / `docs(scope): 摘要`。
- 合并回 `main` 使用 `git merge --no-ff`，保留阶段历史。
- 发布版本时打 tag `v0.0.x.a`（只允许改 x 位），由 release workflow 构建产物。

## 版本号

版本号权威事实是仓库根目录 `facts.json5` 的 `project.version`；`facts sync` 将其
写入 `internal/version/version.go` 与文档受管位置。`Makefile`、测试、CI、release
再从 `internal/version/version.go` 或 tag 派生。升版时：

1. 修改 `facts.json5` 的 `project.version`；
2. 运行 `make facts-sync`（会构建本地 facts 并执行 `facts sync`）；
3. `make vet test cross verify`（`verify` 包含 `facts check`，会校验文档一致性）；
4. 提交后打 tag 并推送。

## 代码约定

- 架构、依赖方向与复杂度边界见 [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)；
  新增 import/文件拆分前先运行 `make arch`。
- 功能冻结：不新增功能；只做结构、复杂度与工程治理改动，行为变化必须有需求批准。
- 注释使用中文（导出符号 doc 以符号名开头），复杂逻辑必须有中文说明。
- 不新增第三方依赖、不新增命令；命令/标志/错误码/JSON 字段只增不删。
- 不修改测试来放宽断言（除非需求明确变更并更新文档）。
- 子进程只允许 `--require-clean` 调用 git，必须直调、不经 shell。
- 输出必须确定：无时间戳、无颜色、无 locale 依赖。

## 提交前检查

- [ ] `go vet ./...`
- [ ] `go test ./...`
- [ ] `make cross`（涉及平台/构建时）
- [ ] 涉及行为变化时更新 README / USER_GUIDE / CHANGELOG / TODO
- [ ] 新增/更新黄金用例
