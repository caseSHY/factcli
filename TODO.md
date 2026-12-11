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
   TASK §1 写 `module facts`，予以保留。只发布二进制 CLI、不提供 library API，
   `module facts` 满足本地构建与交叉编译；若未来需要 `go install <repo>/cmd/facts@ver`，
   需要改成 `github.com/caseSHY/factcli` 并同步内部 import。

4. **`--dry-run` 适用范围**
   TASK §6 的语法行只在 `sync` 下列出 `--dry-run`，§6.4 却要求所有维护命令共用 writer 并支持
   `--dry-run` 打印 diff。实现：`sync --dry-run` 报告将修复的 slots；维护命令 `--dry-run`
   打印 `facts.json` 行级 diff；两者都不写盘。

5. **`--hook` 与 `--json` 同时给出**：hook 优先，只输出单行决策 JSON。

6. **Windows**：DESIGN §16.2 明确本轮不覆盖。发布产物仅
   `darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`。

---

## B. TASK 未规定、由实现决定的行为

1. **根目录发现**：从当前目录向上查找最近的 `facts.json`；找不到 → `E_CONFIG`，退出 2。
   这样才能在子目录、Git hook、Agent 编辑路径下调用。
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
9. **维护命令与缺失配置**：`set`/`unset`/`attach`/`detach` 需要已存在的 `facts.json`；
   不提供“从零隐式生成配置”的行为（用户需先放置最小配置）。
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
    多文件写入中途失败时已写入的文件不回滚（TASK 只要求“任一目标 blocked 整体不写”）。
20. **权限位**：原子写保留原文件权限位；文件不存在时使用 0644。
21. **规模红线未达标**：TASK §8.5 上限 1200 行（预期 600–900）。完整实现（手写 JSON5 扫描器、
    3 定位器、保护清单、9 命令、文本/JSON 双输出）实测约 3500 行（含注释与空行；逻辑行约 3100）。
    经用户确认“完整实现优先”，在此记录超线。后续若要达标需删减规格或重构，不建议为行数牺牲行为。
22. **`facts.json` 的 BOM / CRLF**：按 TASK 规定必须是 UTF-8 无 BOM、LF；读取时标准库 JSON 解码器
    会拒绝 BOM，属预期。写回统一为规范形（LF、结尾换行）。

---

## C. 尚未实现 / 后续可做

- Windows 平台产物（不在本轮范围）。
- YAML / TOML / XML / HCL 的结构化定位（DESIGN §13 明确非目标）。
- `--paths` 仅前缀匹配，不支持 glob。
- 跨进程写互斥：设计明确不引入锁文件，依赖 rename 原子性与哈希校验。
- DESIGN §16.3 的冷启动 / 全量 check 性能指标未落成基准测试。
- `attach --append --dry-run` 只打印配置 diff，不预览目标文件的追加行。
- marker 检测停留在文本层（先找注释前缀，再按字面匹配），不构建词法分析；
  注释符出现在字符串中时理论上可能误判（概率低，未触发验收用例）。
- DESIGN §15 的“真实仓库人工验收”未执行；12 个黄金用例 + 单元测试 + 手工端到端已验证。
- 值形如密钥的拒绝只覆盖 TASK 列出的模式，不做熵检测。
- 配置中重复 JSON key 由标准库解码器取最后一个值，未单独报 `E_CONFIG`（TASK 未规定）。
- 版本升级需要手工同步的多处位置见 README“版本策略”小节；后续可改为单一版本源 + 链接注入。
