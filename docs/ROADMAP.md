# 路线图

**当前阶段：功能冻结（0.0.6.a 解冻两项已实施后恢复冻结）。**
（外部方案处置见 [DECISIONS.md](DECISIONS.md)）后续新增功能/行为需要明确需求批准；
结构与复杂度见 [ARCHITECTURE.md](ARCHITECTURE.md)，历史见 [../CHANGELOG.md](../CHANGELOG.md)。

版本号形如 `0.0.x.a`，每完成一组改动提升一次 `x`。

## 已完成：0.0.11.a（Windows 支持）

- Windows arm64/amd64 构建与发布（exe + zip）；Windows 真实运行 CI job。
- `internal/config/lock_windows.go` 使用 LockFileEx 实现配置进程锁（与 Unix flock 对应）。
- 跨平台测试适配（目录权限相关测试在 Windows 使用失败注入路径）。
- `make cross`、CI cross、release workflow 扩展为六平台。

## 已完成：0.0.10.a（可靠性与安装）

- Schema 一致性测试（零依赖最小 JSON Schema 校验）与覆盖率 ≥75% 门禁纳入 verify/CI。
- CI 增加 macOS 真实运行 smoke；修复 fuzz 目标名并新增配置解析 fuzz。
- 写入失败注入测试；回滚失败汇总残余文件；明确“进程崩溃/断电不承诺自动恢复”。
- 事实文件写回增加外部编辑哈希复核。
- 每命令 `--help` 输出完整参数。
- 模块路径改为 `github.com/caseSHY/factcli`，支持 `go install`。

## 已完成：0.0.9.a（移除 marker 旧格式）

- 破坏性升级：删除 marker 定位器/字段/参数/文档/测试；旧配置 `E_CONFIG`，迁移到 inline。
- formats 收敛为 json/json5/pattern/inline；schema 同步。

## 已完成：0.0.8.a（inline 成为默认文本标记）

- 文本文件 `attach` 自动推断 `inline`；`--append` 默认追加注释包裹的 inline 标记；
  显式 `--format marker` 保留旧注释标记。
- README/用户手册/示例迁移到 inline；marker 作为兼容定位器保留。

## 已完成：0.0.7.a（用户批准的 inline 定位器）

- 新增第 4 种定位器 `inline`：`{facts.<fact-key>:<value>}`，自带事实 key，可在任意文本中使用，
  多次出现共享 Slot，只替换值区间；限制 encode raw、值不含 `}`/换行。
- 设计参考华为 HarmonyOS element 资源的 name/value 表与 `$r('app.type.name')` 命名引用，
  但采用“引用与当前值一起写入文本”的静态方案，不引入运行时资源解析。
- 新增 locate/config/check 测试与 `sync_inline` / `attach_inline` 黄金用例。

## 已完成：0.0.6.a（解冻实施两项）

- 事实文件维护命令保留可附着注释（文件头/条目上方/行尾/文件尾），仍按规范形排序缩进。
- sync JSON 增加 before/written/after，`ok` 语义定义为命令成功完成；退出码语义不变。
- 新增注释保留与 sync JSON 语义测试；发布后恢复功能冻结。

## 已完成：0.0.5.a（行为修正）

- `--paths` 改为路径段边界匹配（`app` 不再命中 `application.json`）。
- `sync` 写入后自动复核，正常修复后无需再手动 check。

## 已完成：0.0.4.a（结构与复杂度治理）

- 包内按职责拆分文件；新增依赖方向静态核查 `internal/archtest`。
- pattern 定位最坏 O(n²) → O(n)；check 空间上界 O(最大单文件 + Slot)。
- 新增定位器/大文件基准与 `make bench`/`make arch`；架构与复杂度文档。
- 无功能/行为变化。

## 待批准的功能项（功能冻结，不实施）

1. **多事实文件（monorepo）**
   - `--config` 可重复；一次命令聚合多个事实文件的 Slot、汇总 JSON 与退出码（2 > 1 > 0）。
   - 跨文件位置冲突检测：同一物理目标位置被两个事实文件登记、且期望值不同 → `E_CONFIG`。
   - 维护命令仍只允许单一事实文件；`get`/`list` 明确输出所属事实文件。
2. **定位能力补齐**
   - 路径 key 转义（key 含 `.`/`[`）与连续 selector（`arr[#0][#1]`）。
   - marker 注释风格可选（如 `<!-- [name] -->`），HTML 内联标记的字符串误判防护。
3. **输出契约增强（剩余项）**
   - JSON 信封增加 `configPath`、`dryRun` 等字段（sync 的 written 已在 0.0.6.a 提供）。
   - hook 决策补充聚合计数。
5. **工程化**
   - JSON Schema 进入 CI 校验；用户手册英文版；pre-commit 示例纳入文档。
   - 版本源、发布说明、安装渠道（Homebrew）等持续完善。

## 工程与生态（不含功能扩展）

- Windows 已支持（见 0.0.11.a）；后续可补充 junction/长路径等深度测试。
- 安装渠道：Homebrew、shell completion（`go install` 已支持）。
- 安全：密钥熵检测、配置文件严格 UTF-8/大小上限。
- 测试：真实仓库验收、覆盖率门槛、黄金用例并行化、跨平台 CI 矩阵。
- 可观测性：CI 注解 / SARIF 输出；大规模仓库性能基准与同文件多 Slot 批量定位。
- 性能：评估不引入状态文件的缓存策略（保持“无常驻、无索引”原则）。

## 明确不做

与 [DESIGN.md](DESIGN.md) §13 一致：二进制文档、锁文件/生成物改写、YAML/TOML/XML/HCL
结构化解析、双向同步、模板生成、格式化/重排、语义展开、正则引擎、MCP/SDK、
多文件互校（无中心源）。
