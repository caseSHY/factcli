# 路线图

**当前阶段：功能冻结。**（外部方案处置见 [DECISIONS.md](DECISIONS.md)） 只做结构、复杂度与工程治理，不新增功能与行为；下列“功能项”
需要明确需求批准后才排期，不会自动实施。0.0.3.a 修复记录见
[../CHANGELOG.md](../CHANGELOG.md)，结构与复杂度见 [ARCHITECTURE.md](ARCHITECTURE.md)。

版本号形如 `0.0.x.a`，每完成一组改动提升一次 `x`。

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
2. **事实文件注释保留**
   - `set/unset/attach/detach` 改为最小字节编辑（或“注释附着” writer），保留手写注释与现有格式。
   - 保留失败时回退到规范化写回，并在输出中提示。
3. **定位能力补齐**
   - 路径 key 转义（key 含 `.`/`[`）与连续 selector（`arr[#0][#1]`）。
   - `--paths` 改为路径段边界匹配（避免 `app` 命中 `application.json`）。
   - marker 注释风格可选（如 `<!-- [name] -->`），HTML 内联标记的字符串误判防护。
4. **输出契约增强**
   - JSON 信封增加 `configPath`、`dryRun`、`written` 等字段（只增不删）。
   - `sync` 输出修复后状态与写入统计；hook 决策补充聚合计数。
5. **工程化**
   - 模块路径改为 `github.com/caseSHY/factcli`，支持 `go install`。
   - JSON Schema 进入 CI 校验；用户手册英文版；pre-commit 示例纳入文档。
   - 版本源、发布说明、安装渠道（Homebrew）等持续完善。

## 工程与生态（不含功能扩展）

- Windows 平台支持（含路径分隔符、文件锁、原子写差异）。
- 安装渠道：Homebrew、`go install`、shell completion。
- 安全：密钥熵检测、配置文件严格 UTF-8/大小上限。
- 测试：真实仓库验收、覆盖率门槛、黄金用例并行化、跨平台 CI 矩阵。
- 可观测性：CI 注解 / SARIF 输出；大规模仓库性能基准与同文件多 Slot 批量定位。
- 性能：评估不引入状态文件的缓存策略（保持“无常驻、无索引”原则）。

## 明确不做

与 [DESIGN.md](DESIGN.md) §13 一致：二进制文档、锁文件/生成物改写、YAML/TOML/XML/HCL
结构化解析、双向同步、模板生成、格式化/重排、语义展开、正则引擎、MCP/SDK、
多文件互校（无中心源）。
