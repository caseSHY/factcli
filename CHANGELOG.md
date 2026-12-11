# Changelog

本文件按时间倒序记录对外可见变化。版本号格式 `0.0.x.a`，发布后只允许修改 `x` 位。

## [0.0.5.a] - 2026-12-11

### Fixed
- `--paths` 改为规范化相对路径 + 路径段边界匹配：`--paths app` 不再误命中
  `application.json`/`application/`；覆盖 `/`、`./`、重复分隔符与文件/目录两种前缀。
- `sync` 写入后自动复核：修复完成后立即重新判定受管位置，复核失败以 `E_IO` 退出 2，
  不再输出“看似成功”的结果；正常修复流程无需再手动 `checks`。

### Docs
- 新增 [docs/DECISIONS.md](docs/DECISIONS.md)：对《factcli 完整改进方案》及用户意见建议
  的逐条处置（已实施 / 待批准 / 明确不做）。
- 用户手册补充 sync 自动复核语义；README 快速开始说明无需再 check。
- Makefile `facts-sync` 接受“有 drift 已写入”的退出码 1。

### Engineering
- 新增 `--paths` 单元测试与黄金用例 `paths_segment`；全部既有测试/黄金用例保持通过。
- 无新命令/标志/状态/定位器；功能冻结策略未变。

## [0.0.6.a] - 2026-12-11

### Added
- **事实文件维护保留注释**（解冻实施）：`set` / `unset` / `attach` / `detach`
  重写事实文件时保留文件头注释、facts/targets 条目正上方连续注释、行尾注释与文件尾注释；
  仍按规范形排序/缩进，无法归属的游离注释不保证保留。
- **sync JSON 三阶段语义**（解冻实施）：`sync --json` 增加 `before` / `written` / `after`；
  `ok` 定义为命令成功完成（无 blocked 且写入后复核通过；dry-run 允许 drift）；
  `summary` 保留写入前统计以兼容旧消费方；退出码仍反映写入前状态。
- 新增黄金用例 `attach_keeps_comments`，更新 `config_json5_set`（注释保留）、
  新增 `sync_json_test.go`（写入/blocked/dry-run 三种语义）。

### Changed
- 事实文件注释不再因维护命令丢失（此前会按规范形重写并删除注释）。

### Notes
- 本次为经确认的有限解冻（仅上述两项）；发布后恢复功能冻结，不改动命令/标志/状态/定位器。

## [0.0.7.a] - 2026-12-11

### Added
- **新定位器 `inline`**（用户批准解冻，参考华为 HarmonyOS element 资源的命名引用思路）：
  语法 `{facts.<fact-key>:<value>}`，自带事实 key，可在任意文本文件（Markdown/代码/配置）中使用，
  不要求位于注释；同一 fact 可出现多次并共享 Slot；只替换冒号后、`}` 前的值区间。
- 规则：值两侧空白先 TrimSpace 再比较、写回保留空白；只支持 `encode: raw`；
  事实值不得含 `}`/换行；缺 `}` 或值跨行 → `blocked: ambiguous`；locator 显示 `inline:<key>`。
- `facts attach <file> --fact <key> --format inline`；`describe --json` 的 `formats` 增加 `inline`；
  JSON Schema 同步更新。
- 新增 locate/config/check 单元测试与黄金用例 `sync_inline`、`attach_inline`。

### Notes
- 本次为经确认的有限解冻（仅新增 inline 定位器）；其余功能仍冻结，未新增命令/状态/配置字段。

## [0.0.8.a] - 2026-12-11

### Changed
- **inline 成为文本文件的默认标记语法**：`facts attach <file> --fact <key>` 对
  Markdown/代码/配置等文本文件自动推断 `format: inline`（此前推断 `marker`）；
  需要旧注释标记时显式 `--format marker`。
- `attach --append` 默认追加 inline 标记，并按文件注释语法包裹
  （如 `<!-- {facts.app.version:2.4.0} -->`、`// {facts.app.version:2.4.0}`）；
  `--format marker --append` 仍生成旧注释标记。
- README / README.en / 用户手册示例、`examples/basic` 全量迁移到 inline；
  marker 保留为显式兼容定位器，既有 marker 配置与测试继续有效。

### Added
- `locate.AppendInlineLine` 与 `attach --append` 的 inline 支持；
  新增 `TestAttachAppendInlineRejectsBrace`，更新 `attach_append` 黄金用例。

### Notes
- 本次按用户要求替换“绝大多数标记”；未删除 marker 能力，保证旧仓库无需强制迁移。

## [0.0.9.a] - 2026-12-11

### BREAKING
- **移除 marker 旧格式**：删除 `marker` 定位器、`targets[].marker` 字段、`--marker` 参数
  与 marker 相关文档/测试。含 `format: "marker"` 或 `marker` 字段的旧配置现在直接
  `E_CONFIG`，不做兼容回退；请迁移为 inline（推荐）、json/json5 或 pattern。
- `attach --append` 仅支持 inline；不再生成 `<!--[name]-->...<!--[/name]-->` 旧标记。
- 测试夹具中的 marker 用例已迁移为 inline（`check_ambiguous_inline`、`check_missing`、
  `get_drift`、`list_files`、`detach_keeps_file`、`unset_cascade`、`attach_keeps_comments`），
  删除冗余 `sync_marker_multi`。

### Changed
- `describe --json` 的 `formats` 现为 `json/json5/pattern/inline`；JSON Schema 同步删除 marker 字段。
- README / README.en / 用户手册 / 架构文档移除 marker 说明；用户手册增加 0.0.9.a 迁移说明。

### Notes
- 依项目兼容性策略执行破坏性升级；0.0.8.a 的“inline 默认 + marker 兼容”过渡结束。

## [Unreleased]

### Examples / Tests
- 新增 `examples/large-multiformat`：仿开源 monorepo 的 100 个独立受管文件、100 个事实，
  覆盖 JSON(15)/JSON5(15)/inline(40)/pattern(30)，每个文件插入无关内容与伪标记干扰项
  （含约 20 KB padding、未登记 fact 的伪标记）。
- 新增 `internal/cli/example_large_test.go`：断言 100 个 Slot 全一致、文件数=100，
  并对目录做哈希快照验证无 drift 时 `sync` 零字节写入（无关内容不被改写）。
- Makefile 新增 `make example-large-check`；新增 `examples/README.md` 索引。

### Chore
- 仓库自身开始使用 factcli 管理文档事实：根目录 `facts.json5` 的 `project.version`
  是版本权威源，`facts sync` 写入 `internal/version/version.go` 与 README/用户手册中的受管位置；
  `make facts-check`/`make verify` 在本地与 CI 校验一致性。无功能/行为变化。

## [0.0.4.a] - 2026-12-11

### Refactored（无行为变化，功能冻结）
- 结构拆分：`json5`（类型/扫描/归一化）、`check`（编排/文件/保护/取值）、
  `cli`（分发/事实文件/check-sync/维护命令）、`report`（判定/能力/维护/文本）按职责拆分，
  单文件职责清晰；新增 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) 说明依赖方向、文件布局与复杂度。
- 依赖方向核查：新增 `internal/archtest`，静态校验内部包依赖规则（不允许反向依赖 cli/命令入口），
  随 `go test ./...` 与 CI 执行。
- 复杂度保障：
  - pattern 定位在 suffix 缺失时直接结束扫描，消除“大量前缀 + 无 suffix”时最坏 O(n²)，
    1 MiB 最坏用例约 15 µs（O(n)）。
  - check 改为逐文件分组处理，处理完立即释放文件内容，空间复杂度从
    O(所有受管文件总大小) 降为 O(最大单文件 + Slot 数)；新增白盒测试核查缓存释放。
  - 新增定位器基准（JSON 1 MiB、marker、pattern 最坏情况）与检查大文件基准，
    `make bench` 可复现；文档记录时间/空间边界。
- 工程性重构：check 引擎构造与执行分离（`newEngine`/`run`），便于测试与释放逻辑核查；
  维护命令共用 helper 集中；Makefile 增加 `make bench` / `make arch`。
- 无新功能、无命令/标志/错误码/JSON 字段变化；27 个黄金用例与全部单元测试保持通过。
- 版本号升至 `0.0.4.a`（仅 x 位变化）。

## [0.0.3.a] - 2026-12-11

### Fixed（安全与正确性）
- 禁止把 `.git/`、`.hg/`、`.svn/` 等版本库元数据目录登记为受管文件（`blocked: protected`），
  避免 `sync` 改写 Git 配置/hook。
- marker 行注释只接受独立注释行；代码字符串中的伪标记不再被识别为受管位置，
  避免误改源码字符串。文档同步说明该收紧规则。
- 严格 JSON 事实文件也检测重复 key（与 JSON5 路径一致），不再静默 last-wins。
- `sync` 改为两阶段提交：先为全部文件准备临时文件，全部就绪后统一 rename；
  中途失败会回滚已替换文件，不再出现“只写了一部分目标文件”。
- 维护命令（`set`/`unset`/`attach`/`detach`）对事实文件加进程级排他锁，
  防止多 Agent/多进程并发读改写丢更新。
- `attach --append/--sync` 显式请求后若最终仍非 `ok`，命令以非 0 退出；
  marker 目标的事实值包含闭合标记会在配置校验阶段被拒绝（`E_CONFIG`）。

### Engineering
- 版本号改为单一来源 `internal/version/version.go`；Makefile/测试/CI/release 均从该文件或 tag 校验。
- 新增中文用户帮助：`facts --help`、`facts <cmd> --help`、`facts --version`。
- 原子写补充目录项 fsync；写入完成后尽力持久化 rename。
- 新增 JSON5/定位器模糊测试、竞态检测 CI、Go 1.22 + stable 双版本 CI、
  release tag 与版本源一致性校验。
- 实现代码补充中文注释；新增 CONTRIBUTING / SECURITY / CHANGELOG / issue 模板 /
  PR 模板 / JSON Schema / pre-commit 示例 / 英文 README。
- 新增回归用例：VCS 元数据保护、marker 字符串误判、严格 JSON 重复 key、
  配置锁、两阶段回滚、不安全 append、help/version。

## [0.0.2.a] - 2026-12-11

### Added
- 默认事实文件改为 JSON5 `facts.json5`，支持注释、无引号 key、单引号、尾逗号、BOM、
  十六进制/下划线数字；兼容旧 `facts.json`。
- 全局 `--config <file>` 指定标准事实文件；`describe --json` 暴露配置发现能力。
- 新增完整用户手册 `docs/USER_GUIDE.md`。
- 统一 `internal/json5` 引擎，定位器与配置解析共用；检查性能显著提升。

### Changed
- 维护命令按规范形重写事实文件时不再保留手写注释（check/sync/get/list 不改事实文件）。

## [0.0.1.a] - 2026-12-11

### Added
- 首个公开版本：check/sync/get/list/set/unset/attach/detach/describe 九个命令，
  JSON/JSON5 路径、marker、pattern 三种定位器，三态判定与退出码，
  锁文件/生成物/二进制/越界保护，原子写与 `--require-clean` Git 基线。
