# TODO — 未覆盖问题、解释差异与实现决定

本文件按 `docs/TASK.md` 的要求，记录 TASK 未规定、规定之间冲突、或实现需要自行决定的行为。
每条写明当前决定，避免后续实现者再次猜测。**任何新增行为前先在此登记。**

---

## A. TASK 内部冲突与解释

1. **fact key 正则与示例冲突**
   TASK §2 规定 key 匹配 `^[a-z0-9]+(\.[a-z0-9]+)*$`，但同节与 DESIGN 的全部示例使用 camelCase
   （`app.apiBase`、`feature.newHome`、`apiBase`）。实现允许 `A-Z`：
   `^[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`。若必须严格小写，TASK/DESIGN 示例需全部改写。

2. **仓库目录结构**
   用户明确选择“Go 模块在仓库根，文档移入 `docs/`”，与 TASK §1 的 `facts/` 子目录树不同。
   实现以用户选择为准；`go vet ./...`、`go test ./...` 在仓库根运行。

3. **模块路径**
   已改为 `github.com/caseSHY/factcli`，支持 `go install`（0.0.10.a）；TASK §1 的
   `module facts` 为历史基线。

4. **`--dry-run` 适用范围**
   TASK §6 的语法行只在 `sync` 下列出 `--dry-run`，§6.4 却要求所有维护命令共用 writer 并支持
   `--dry-run` 打印 diff。实现：`sync --dry-run` 报告将修复的 slots；维护命令 `--dry-run`
   打印 `facts.json` 行级 diff；两者都不写盘。

5. **`--hook` 与 `--json` 同时给出**：hook 优先，只输出单行决策 JSON。

6. **Windows**：DESIGN §16.2 明确本轮不覆盖。发布产物仅
   `darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`。

7. **默认事实文件从 `facts.json` 改为 `facts.json5`（JSON5）**
   用户要求“默认使用 JSON5 配置，支持注释”。实现：发现顺序 `facts.json5` → `facts.json`，
   两者都支持 JSON5 语法；旧仓库无需迁移即可继续工作。TASK/DESIGN 中的 `facts.json` 表述
   作为历史基线保留，不修改原文，以本文件与用户手册为准。
   新增全局选项 `--config <file>` 指定标准事实文件；此时仓库根 = 该文件所在目录。
   `describe --json` 增加 `config{flag,default,candidates}` 字段（只增不删）。
   `0.0.6.a` 起维护命令保留可附着注释（文件头、条目上方、行尾、文件尾），
   但重写仍按规范形排序/缩进，无法归属的游离注释不保证保留；
   `check`/`sync`/`get`/`list` 从不改写事实文件。

---

## B. TASK 未规定、由实现决定的行为

1. **根目录发现**：从当前目录向上查找最近的事实文件（每个目录先 `facts.json5` 后
   `facts.json`）；找不到 → `E_CONFIG`，退出 2。`--config` 显式指定时不再查找，
   仓库根 = 事实文件所在目录。这样才能在子目录、Git hook、Agent 编辑路径下调用。
2. **`get` 查询不存在的事实** → `E_NOT_FOUND`，退出 2。TASK 只规定 `get` 正常退出 0、配置错误退出 2。
3. **`get` / `list` / 维护命令的 `--json` 结构**：TASK 只给出 `check`/`sync` 与 `attach` 示例，
   其余按“字段只增不删”扩展：
   - `get`：`fact {key,value}` + `targets[]` + `summary {ok,drift,blocked}`
   - `list`：`facts[]`，`--files` 时 `files[]`
   - 维护命令：`schema/tool/version/command/ok/changed` + 可选 `key`/`value`/`slot`/`removed`/`diff`
4. **`describe` 文本输出格式**：TASK 只规定 `--json`；文本按 commands / states / blockedCodes /
   errorCodes / formats / limits 分区输出。
5. **文本措辞**：`N slot(s) written across M file(s)`、`attached <id>  <state>`、`detached N target(s)`、
   `unset <key>`、`all consistent` 等无 TASK 逐字规定，采用稳定、可脚本化的短句。
6. **`attach` 默认行为**：只登记、随即只读预检；定位不到（`missing`）时登记仍成功，输出 `hint`，退出 0。
7. **`attach --append`**：要求目标文件已存在（不创建新文件）；文件不以换行结尾时先补 `\n`，
   再按注释符写一行标记与值，行尾 `\n`（符合 TASK“先补 `\n`”）。
8. **`attach --sync`**：只修复本次登记的 Slot，不触碰其他文件。
9. **维护命令与缺失配置**：`set`/`unset`/`attach`/`detach` 需要已存在的事实文件
   （`facts.json5` 或 `facts.json`）；不提供“从零隐式生成配置”的行为（先放置最小配置）。
   `--config` 指向的文件不存在 → `E_CONFIG`。
10. **`E_DUPLICATE` 判定**：同 `file` + 同 locator（与 fact 无关）。同一位置不能被两个事实同时管理。
11. **路径归一化**：`attach`/`detach` 对文件参数做 `path.Clean`；手写配置中的 `./a.json` 保留原字符串。
12. **字段与格式不匹配**（如 json 目标带 `marker` 字段）→ `E_CONFIG`，不静默忽略。
13. **目标文件结构损坏**：TASK 无对应 blocked code，归为 `ambiguous`（结构歧义），不写盘。
14. **JSON5 支持范围**：注释、无引号 key、单/双引号、尾逗号、跨行值、BOM、`\uXXXX`；
    不支持 Infinity / NaN / 十六进制浮点；重复 key、字段选择器歧义均视为 `ambiguous`。
15. **pattern 捕获跨行**：`*` 不在末尾且 suffix 出现在后续行时，捕获可跨行；
    TASK 只规定“`*` 在末尾时匹配到行尾”。
16. **marker 空白**：span 取 `TrimSpace` 后的值核心区间；比较前 trim，写回时保留原有前后空白。
17. **`--require-clean` 语义细化**：
    - 未跟踪或不在 `HEAD` 中的文件 → 视为干净（TASK §5.5）。
    - 基线中定位不到受管位置、或 span 数量变化 → 视为 `tampered`（无法证明干净，保守阻断）。
    - `git` 命令非零退出（非“不在仓库”场景）按“未跟踪/干净”处理；TASK 未定义，后续可细化。
18. **Git 子进程参数**：TASK §8.4 要求“参数为常量”，但 `git show HEAD:<file>` 必须携带动态文件路径。
    子进程集中在 `internal/vcs`，直调 `exec.Command`、不经 shell，路径来自已校验的配置。
19. **TOCTOU**：写入前重算 sha256；与检查时不一致则 `E_IO` 并放弃该文件写入。
    `0.0.3.a` 起 `sync` 使用两阶段提交：全部文件先准备临时文件，全部就绪后统一 rename；
    中途失败会回滚已替换文件，避免“只写了一部分目标文件”。
20. **权限位**：原子写保留原文件权限位；文件不存在时使用 0644。
21. **规模红线未达标**：TASK §8.5 上限 1200 行（预期 600–900）。
    `0.0.4.a` 实测 5018 行（含注释与空行；逻辑行 4072，不含 `*_test.go`），
    38 个实现文件 / 12 个包，其中中文注释约 600 行。TASK 红线未达成；
    经用户确认“完整实现优先”，在此记录。`0.0.4.a` 不做功能扩展，只做结构/复杂度/工程治理，
    详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。
22. **事实文件的 BOM / CRLF**：JSON5 读取允许 BOM 与任意换行；写回统一为规范形
    （UTF-8 无 BOM、LF、结尾换行）。严格 JSON 且无 BOM 的配置走 `json.Valid` 快路径，
    跳过 JSON5 归一化，与旧版解析性能持平。

---

## C. 尚未实现 / 后续可做

**当前处于功能冻结**：只允许结构、复杂度与工程治理改动，不新增命令/标志/行为；
外部方案/意见建议的逐条处置见 [docs/DECISIONS.md](docs/DECISIONS.md)；
以下功能项需明确需求批准后才会排期，见 [docs/ROADMAP.md](docs/ROADMAP.md)：

-（功能项，待批准）

- **多事实文件**：`--config` 一次只能一个；无跨文件聚合报告与跨文件位置冲突检测。
- **注释保留边界**：维护命令保留可附着注释（文件头/条目上方/行尾/文件尾），
  但重写仍按规范形排序/缩进；无法归属的游离注释不保证保留。
- `--paths` 仍为纯前缀匹配（`app` 会命中 `application.json`）。
- 结构化定位仍只支持 JSON/JSON5；YAML / TOML / XML / HCL 为 DESIGN §13 明确非目标。
- 路径 key 不能包含 `.`/`[`，单段只能一个 selector（`arr[#0][#1]` 不支持）。
- Windows 平台产物已加入（0.0.11.a）；`lock_windows.go` 使用 LockFileEx，非 unix/windows 平台仍为占位。
- 目标文件写入无跨进程锁：`sync` 依赖两阶段提交 + 哈希校验；两个 sync 并发仍可能后写覆盖先写。
- HTML 风格 marker 仍为文本层匹配（行内标记受支持），极端情况下字符串内容可能误判；
  行注释风格已收紧为独立注释行。
- DESIGN §15 的“真实仓库人工验收”未执行；27 个黄金用例（含 TASK 规定 12 项）+ 42 个
  单元/模糊测试函数 + 手工端到端已验证。
- 值形如密钥的拒绝只覆盖 TASK 列出的模式，不做熵检测。
- 性能基准为合成用例；同文件多 Target 仍会重复扫描文件（每条 Target 定位一次，属定位器语义）。
- 模块路径已改为 `github.com/caseSHY/factcli`，支持 `go install`（0.0.10.a）。

---

## E. 0.0.3.a 安全/正确性修复与工程化记录

已修复（0.0.3.a，详见 [CHANGELOG.md](CHANGELOG.md)）：

1. `.git/` `.hg/` `.svn/` 版本库元数据目录加入保护清单（`blocked: protected`）。
2. 行注释 marker 收紧为“独立注释行”，不再把代码字符串里的伪标记当真；
   行内 HTML marker 仍支持。
3. 严格 JSON 事实文件增加重复 key 检测，与 JSON5 归一化路径语义一致。
4. `sync` 两阶段提交 + rename 失败回滚，消除多文件部分写入。
5. 维护命令对事实文件加进程级排他锁（flock，锁文件位于系统临时目录）。
6. `attach --append/--sync` 最终仍非 `ok` 时命令非 0 退出；marker 目标值含闭合标记 →
   `E_CONFIG`；事实值禁止控制字符。
7. 工程化：版本号单一来源、`--help/--version`、目录 fsync、CI（Go 1.22+stable、race、
   fuzz、四平台）、release tag 与版本源一致性校验、CHANGELOG/CONTRIBUTING/SECURITY/
   issue/PR 模板/JSON Schema/pre-commit 示例/英文 README、全仓中文注释。
8. 模糊测试发现并修复 JSON5 数字重复符号（如 `--1`）归一化错误。

新增回归覆盖：VCS 元数据保护、marker 字符串误判、严格 JSON 重复 key、配置锁互斥、
两阶段回滚、不安全 append、help/version、JSON5 重复符号。

## D. 0.0.2.a 性能重构记录（Occam / 第一性原理）

基准：Apple M2，`go test -run '^$' -bench . -benchmem ./internal/check`，
50 个 JSON 文件 / 500 个 Slot。

| 指标 | 0.0.1.a | 0.0.2.a | 变化 |
|---|---|---|---|
| `BenchmarkCheck` | 3.04 ms/op | 1.59 ms/op | −48% |
| 每次判定分配 | 2.43 MB/op | 284 KB/op | −88% |
| 每次判定分配次数 | 40,070 | 3,365 | −92% |
| `BenchmarkConfigLoad` | 0.39 ms/op | 0.79 ms/op | 增加重复 key 检查后的代价（仍远低于 10ms 冷启动目标） |
| CLI `check --json`（含进程启动） | — | ≈6.5 ms | — |

主要改动（按收益排序）：

1. **统一 JSON5 引擎**（`internal/json5`）：环境/字符串/数字/遍历只有一份实现，
   定位器与配置解析共用；替换原先 locate 内的扫描器与 config 的 strict-JSON 双路径。
2. **流式对象遍历 + 原始 key 比较**：定位路径时不再为每个对象构造 member 切片，
   key 无转义时按字节比较、不分配字符串；只统计目标 key 的重复命中。
3. **文件访问一次打开 + 目录级符号链接缓存**：用 `open→fstat→read` 取代
   `stat→read`，逐目录缓存 symlink 解析结果；不再对每个文件 `EvalSymlinks` 全路径。
4. **懒哈希**：只有最终为 drift、可能需要写入的文件才计算 sha256。
5. **按需编码**：只有 drift slot 才生成 `to` token。
6. **配置解析单次校验**：移除 Parse 阶段的重复 ValidateTarget；`facts.json` 仍为严格 JSON
   时用 `json.Valid` 快路径跳过归一化。
7. **JSON5 归一化器零拷贝优化**：输出缓冲预分配、key/字符串转义快路径、
   小对象用切片查重（>32 键才建 map）。
8. **去除重复/过度逻辑**：目录遍历、数值快速比较（字符串直接相等时跳过 big.Rat）。

保留的取舍：没有为基准引入缓存（文件内容、解析后的 path）——它们会带来失效与正确性负担；
不做 AST/索引；不把 `json5` 拆成更多包。

---

## F. 0.0.4.a 结构与复杂度治理记录（功能冻结）

无行为变化的重构，27 个黄金用例与全部单元/模糊测试保持通过。

1. **包内拆分**：`json5` → `json5.go`/`scan.go`/`normalize.go`；
   `check` → `engine.go`/`file.go`/`protection.go`/`values.go`；
   `cli` → `commands.go`/`repo.go`/`check.go`/`helpers.go`/`getlist.go`/`setunset.go`/`attach.go`；
   `report` → `json.go`/`describe.go`/`maintenance.go`/`text.go`。单文件职责单一。
2. **依赖方向核查**：新增 `internal/archtest`，用 go/parser 静态校验包依赖规则，
   随 `go test ./...` 与 CI 执行；禁止实现包反向依赖 `cli`/`cmd/facts`。
3. **时间/空间复杂度**：
   - pattern 定位 suffix 缺失即结束，最坏情况由 O(n²) 变为 O(n)（1 MiB 用例约 15 µs）；
   - check 按文件分组并即时释放内容，空间上界 O(最大单文件 + Slot)，白盒测试核查；
   - 构造器/执行分离（`newEngine`/`run`），便于测试与空间核查；
   - 新增定位器/大文件基准，`make bench` 可复现。
4. **工程核查**：`make arch`/`make bench`、[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
   记录依赖规则、文件布局、复杂度表与 verification controls；CONTRIBUTING 明确功能冻结与架构约束。
5. **行为不变声明**：0.0.4.a 无命令/标志/错误码/JSON 字段/文本措辞变化；版本仅 x 位从 3→4。

---

## G. 0.0.6.a 解冻实施记录（随后恢复冻结）

按用户确认仅解冻两项行为变更，其余保持冻结：

1. **事实文件维护保留注释**（方案 2.4）：新增 `internal/config/comments.go`，
   用 JSON5 扫描器提取文件头、facts/targets 条目上方连续注释、行尾注释、文件尾注释，
   规范形写回时按条目键/目标身份重新附着；`set/unset/attach/detach` 不再丢弃注释。
   注意：仍按规范形排序/缩进（不是字节级最小编辑）；无法归属的游离注释不保证保留。
2. **sync JSON 语义**（方案 7.4）：`--json` 输出增加 `before` / `written` / `after`；
   `ok` 定义为“命令成功完成”（无 blocked 且写入后复核通过；dry-run 允许 drift），
   `summary` 保留写入前统计以兼容旧消费方；退出码仍反映写入前状态。
3. 测试：新增 `attach_keeps_comments` 黄金用例、更新 `config_json5_set`（注释保留）、
   `sync_json_test.go` 覆盖写入/blocked/dry-run 三种语义；全部既有用例通过。
4. 版本 0.0.6.a（仅 x 位变化）；发布后恢复功能冻结。

---

## H. 0.0.8.a 默认标记迁移记录

按用户“用 inline 语法代替绝大多数标记”的要求：

- `inferFormat` 对文本/代码扩展名由 marker 改为 inline；attach --append 默认写
  注释包裹的 inline 标记（`<!-- {facts.key:value} -->` / `// {facts.key:value}` / `# ...`）。
- `examples/basic`、README、README.en、USER_GUIDE 示例迁移到 inline；
  marker 保留为显式 `--format marker` 的兼容定位器，既有 marker 黄金用例保留。
- 行为变化仅限“自动推断/append 默认值”，命令、状态、退出码、配置字段未变。

---

## I. 0.0.9.a 移除 marker 旧格式记录

按用户“未明确兼容性要求即进行破坏性升级、移除旧格式”的要求：

- 删除 `marker` 定位器（locate/marker.go）、`targets[].marker` 字段、`--marker` 参数、
  `model.FormatMarker`/`MarkerName` 及相关测试/黄金用例。
- 旧配置含 `format: "marker"` 或 `marker` 字段时，因 `DisallowUnknownFields`/format 校验
  直接 `E_CONFIG`，不静默忽略、不自动迁移。
- marker 测试夹具迁移为 inline；删除冗余 `sync_marker_multi`；
  fuzz/bench 改为 inline；schema/describe 的 formats 同步。
- 当前定位器：json/json5/pattern/inline。

---

## J. 0.0.10.a 可靠性迭代记录

按建议顺序完成：

1. Schema/覆盖率 CI：`internal/config/schema_test.go` 实现零依赖 JSON Schema 子集校验，
   校验根/示例事实文件并覆盖非法样例；schema 补 pattern 单星/长度、inline encode 约束；
   `make cover-check`（internal 总覆盖率 ≥75%）纳入 `make verify`。
2. 崩溃与失败注入：`internal/write` 引入文件系统操作钩子；新增 create/write/fsync/rename/
   rollback 失败测试；CommitAll 回滚失败时汇总所有残余文件且继续尽力恢复；文档明确崩溃边界。
3. macOS smoke：CI 增加 macos-latest 的 go test + make verify；修复 fuzz 步骤中
   `FuzzLocateMarker` 旧名称（已改为 `FuzzLocateInline`）并新增 `FuzzParseConfig`。
4. 配置竞态与帮助：配置 SaveFile 校验 LoadFile 时哈希，外部编辑后拒绝覆盖；
   每命令 `--help` 输出详细参数。
5. 生态安装：模块路径改为 `github.com/caseSHY/factcli`，README/USER_GUIDE 增加 go install；
   Homebrew/shell completion 保留在路线图。

---

## K. 0.0.11.a Windows 支持记录

- 新增 `internal/config/lock_windows.go`：kernel32 `LockFileEx`/`UnlockFileEx`，超时轮询、
  进程退出由内核释放；`lock_path.go` 提取共享锁文件路径 helper。
- 平台相关测试：Unix 目录权限制造失败的用例在 Windows 跳过，失败注入测试（write 包）继续覆盖。
- 构建/发布：Makefile `TARGETS` 六平台；Windows 输出 `.exe`；release 额外生成 zip；
  CI cross 六平台；新增 `windows-latest` job（vet/test/build/self-check）。
- 文档更新平台表、Windows 安装/校验、FAQ；版本 0.0.11.a。
