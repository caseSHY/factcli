# 外部改进方案处置记录

本文件回应 2026-12 的《factcli 完整改进方案》及其中“用户/开发者意见建议”。
**前提：默认功能冻结**——保留九个命令、三种状态，不新增命令。
0.0.5.a/0.0.6.a/0.0.7.a 经用户确认解冻了下列明确项，其余仍冻结。

## 一、本次已实施（无破坏性）

| 来源 | 问题 | 处置 |
|---|---|---|
| 方案 3.6 | `--paths` 使用字符串前缀，`app` 会误命中 `application.json` | **已修复**：改为规范化相对路径 + 路径段边界匹配（`file == p` 或 `file` 位于 `p + "/"` 下）；新增单元测试与黄金用例 `paths_segment` |
| 意见 5 | 修改事实后还要手动 `check` 才知道是否一致 | **部分实施**：`sync` 写入后自动复核修复结果，复核失败以 `E_IO` 退出；正常流程无需再跑 check。`set` 仍只改事实文件（见方案 §6.4 与冻结约束），修改事实后仍执行 `sync` |
| 方案 5.2/5.3 | 写入保证范围需要写清 | 保持两阶段提交；README/用户手册/架构文档明确“准备→提交→回滚”的保证范围与崩溃恢复边界 |
| 方案 2.4 | 维护命令重写事实文件丢失注释 | **已实施（0.0.6.a）**：新增注释附着 writer，保留文件头/条目上方/行尾/文件尾注释；仍按规范形排序缩进（非字节级最小编辑），游离注释不保证保留 |
| 方案 7.4 | sync JSON 缺少 before/written/after 且 `ok` 语义不清 | **已实施（0.0.6.a）**：增加 `before`/`written`/`after`；`ok` 表示命令成功完成；`summary` 保留写入前统计；退出码语义不变 |
| 用户需求（0.0.7.a） | 希望用 `{facts.<key>:<value>}` 内联语法实现标记与替换，并参考华为 HarmonyOS element 资源实现 | **已实施**：新增第 4 种定位器 `inline`。语法 `{facts.<fact-key>:<value>}`，自带 fact key，可在任意文本中使用；多次出现共享 Slot；只替换值区间；限制为 encode raw、值不含 `}`/换行；locator 为 `inline:<key>`。华为 element 采用“类型分文件 + name/value 表 + `$r('app.type.name')` 命名引用”，本实现把命名引用与当前值一起写入文本，换取无需运行时环境的确定性字节校验 |

## 二、已确认但暂不实施（需要解冻或破坏性变更批准）

| 来源 | 建议 | 原因 / 计划 |
|---|---|---|
| 方案 3.2 | JSON 路径支持特殊字符 key、连续 selector `arr[#0][#1]` | 需要路径语法版本化（转义规则）并保持旧语法兼容；属于定位能力扩展，冻结期间不做 |
| 意见 3 | 简化 marker 语法（更短、更易写） | marker 语法是已发布契约（`<!--[name]-->值<!--[/name]-->` / `// [name]值[/name]`）。改动会破坏现有仓库；建议保持现状，优先使用 JSON 路径，无结构文本用 pattern。若确需新语法，作为破坏性变更单独评审 |
| 方案 11.6 | 模块路径改为 `github.com/caseSHY/factcli`、Homebrew、Windows 产物 | **部分完成（0.0.10.a/0.0.11.a）**：模块路径与 go install 已完成；Windows exe/zip + LockFileEx + windows-latest CI 已完成；Homebrew 仍待做 |
| Windows 平台（0.0.11.a） | 六平台构建、Windows 运行 smoke、`LockFileEx` 配置锁 | **已实施**；目录权限相关 Unix 测试在 Windows 走失败注入替代路径 |
| 方案 9.3–9.6 | 事务失败注入、字节保留全矩阵、跨平台、性质测试 | 作为后续测试增强项；当前已有黄金字节保留用例、race、fuzz、arch 与基准 |

### 0.0.8.a：用 inline 代替绝大多数 marker（用户需求）

- 文本文件 `attach --format auto` 默认推断 `inline`；`--append` 默认追加注释包裹的 inline 标记。
- README/用户手册/`examples/basic` 的示例与配置迁移到 inline；marker 保留为显式兼容定位器。
- 迁移是“默认选择 + 文档/示例”的变化，不删除 marker 能力；旧配置无需修改，测试同时覆盖两条路径。

### 0.0.10.a：可靠性优先迭代

按用户指定的顺序实施：

1. **Schema/覆盖率 CI**：新增零依赖最小 JSON Schema 校验测试（真实示例 + 非法样例），
   补 schema 约束（pattern 单星/长度、inline encode 限制）；`make cover-check` 以 75% 为门槛并纳入 `make verify`。
2. **崩溃与失败注入**：write 层增加文件系统操作钩子与失败注入测试（create/write/fsync/rename/rollback），
   回滚失败汇总残余文件；文档明确“进程崩溃/断电不承诺自动恢复”。
3. **macOS smoke**：CI 新增 macos-latest 运行 `go test ./...` + `make verify`；修复原 fuzz 目标名，
   新增配置解析 fuzz。
4. **配置竞态与帮助**：事实文件写回前校验读取时哈希，拒绝覆盖外部编辑；每个命令 `--help` 输出完整参数。
5. **生态安装**：模块路径改为 `github.com/caseSHY/factcli`，支持 `go install`；
   Homebrew/shell completion 仍为后续项。

### 0.0.9.a：移除旧 marker 格式（用户要求，破坏性升级）

- 依项目兼容性策略（未声明兼容即按破坏性升级），删除 `marker` 定位器、`targets[].marker`、
  `--marker` 参数及全部 marker 文档/测试；旧配置直接 `E_CONFIG`，不提供降级或自动迁移。
- 文本标记统一为 inline；json/json5/pattern 不变。用户手册提供旧配置迁移说明。

## 三、明确不做（与方案 §12 一致）

- 不引入华为 HarmonyOS 式的运行时资源解析、资源表、ID 编译与多语言限定符目录；
  factcli 只做**源文件内字面值**的一致性检查与替换（inline 是其中的自描述标记形式）。

- 不增加 `init` / `repair` / `validate` / `discover` / `watch` / `serve` / `export` / `import` 等命令。
- 不增加定位器种类、正则表达式、多星通配、MCP/SDK、插件系统、后台服务、数据库、缓存/索引。
- 不自动发现事实、不分析代码依赖、不双向同步、不承担项目知识管理或需求分析。
- 不增加 Fact 字段（description/owner/tags 等）；业务说明放项目自己的文档。
- 不内置 Git Hook 管理；只提供示例配置，Hook 负责检查与阻断，自动修复由开发流程执行。
- 不把两阶段提交宣传为跨文件系统级原子事务；崩溃恢复边界如实说明。

## 四、与用户意见建议逐条对应

1. **CLI 与常见工具一致**：`facts --help` / `facts <cmd> --help` / `facts --version` 已存在；
   `describe` 是给 Agent 的机器可读能力清单（`--json`），不是人类帮助入口，两者保留。
2. **配置文件简单**：事实文件仅 `version` + `facts` + `targets` 三段，JSON5 可注释、可无引号 key；
   维护命令现已保留可附着注释（0.0.6.a），但重写仍按规范形排序/缩进。
3. **标记简单**：保持现有固定语法；行注释必须独立注释行，HTML 支持行内；不做隐式识别。
4. **功能保持单一**：仍是“权威事实 key-value → 受管文件位置”的检查与精确替换，无扩展职责。
5. **修改后自动追踪**：`sync` 已自动复核并输出 before/written/after；`set` 不改目标文件
   （设计约束），修改事实后的标准流程是 `facts sync`（成功后即已校验）而不是“改完再 check”。

## 五、核查控制

- 新增修复均有测试：`internal/check/filter_test.go`、`testdata/paths_segment`；
  `sync` 复核逻辑由全部 sync 黄金用例覆盖（修复后结果必须一致）。
- `make vet test race arch facts-check verify` 与 CI 继续作为合入门槛。
