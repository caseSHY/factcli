# 架构与复杂度说明

本文件说明 factcli 的工程结构、依赖方向、复杂度边界与核查控制（verification controls）。
**功能策略：功能冻结。** 当前阶段只允许重构、性能/复杂度优化与工程治理，
不新增命令、标志、状态、错误码或 JSON 字段；任何行为变化必须先获得明确需求批准并同步文档与测试。

## 1. 包结构与依赖方向

```
cmd/facts                     入口：版本注入、退出码
internal/version              构建时版本源（权威事实来自根 facts.json5 的 project.version，经 facts sync 写入）
internal/model                Fact / Target / Slot / Span / State（纯数据，无内部依赖）
internal/errs                 稳定错误码（无内部依赖）
internal/json5                JSON5 引擎：扫描、遍历、归一化（无内部依赖）
internal/write                字节区间拼接 + 两阶段原子写（无内部依赖）
internal/vcs                  Git 基线（无内部依赖）
internal/locate               三种定位器（json/pattern/inline，依赖 errs、json5、model）
internal/report               文本 / JSON 渲染（依赖 errs、model）
internal/config               事实文件解析、校验、规范形写回、进程锁（依赖 errs、json5、locate、model、write）
internal/check                统一判定、保护清单、空间受限的文件处理（依赖 config、errs、locate、model、vcs）
internal/cli                  命令、标志、退出码、帮助（依赖实现包，不被任何实现包依赖）
internal/archtest             依赖方向的静态核查（仅测试）
```

依赖规则由 [internal/archtest/arch_test.go](../internal/archtest/arch_test.go) 自动校验：
- `model` / `errs` / `version` / `json5` / `write` / `vcs` 不得依赖任何内部包；
- `locate`、`report`、`config`、`check`、`cli` 只能依赖表格中允许的包；
- 任何内部包不得反向依赖 `cli` 或 `cmd/facts`。

拆包原则：一个文件只承担一类职责；修改某类逻辑时只需打开对应文件。

| 包 | 文件 | 职责 |
|---|---|---|
| json5 | `json5.go` / `scan.go` / `normalize.go` | 类型与语法、线性扫描/遍历、归一化与重复 key 检查 |
| check | `engine.go` / `file.go` / `protection.go` / `values.go` | 编排、文件访问与符号链接边界、保护清单、比较/编码/篡改 |
| cli | `commands.go` / `repo.go` / `check.go` / `helpers.go` / `getlist.go` / `setunset.go` / `attach.go` / `usage.go` | 分发与通用解析、事实文件定位与锁、check/sync、维护命令、帮助 |
| report | `json.go` / `describe.go` / `maintenance.go` / `text.go` | 判定信封、能力清单、查询/维护信封、文本输出 |

## 2. 数据流

```
argv ──► cli.Run ──► 事实文件发现/解析（config，JSON5）
                        │
                        ▼
                 check.Run（逐文件分组）
                        │
          ┌─────────────┼─────────────┐
          ▼             ▼             ▼
      locate.Locate  protection    懒哈希（仅 drift）
          │
          ▼
    ok / drift / blocked ──► report（text/JSON/hook）
                        │
                        ▼（仅 sync 且无 blocked）
            两阶段提交 write.PrepareAtomic → CommitAll（rename + 回滚）
```

### 写入保证边界

- `PrepareAtomic` 全部成功后才进入 `CommitAll`；单个 rename 在 POSIX 同目录内是原子操作。
- 提交过程中 rename 失败：尽力回滚已替换文件；**回滚失败会汇总所有恢复失败的文件**并报告，不声称已恢复。
- 两阶段提交**不是**跨文件系统级全局事务；进程在提交中途被 `SIGKILL`/断电时可能留下部分已提交文件，
  没有持久化事务日志，因此**不承诺自动恢复**；临时文件 `.facts-*.tmp` 需人工清理。
- `sync` 写入前对每个文件重算 sha256，检查后文件被外部修改则整体放弃并报 `E_IO`。
- 事实文件维护写回前校验“读取时哈希”，外部编辑过配置会拒绝覆盖。

## 3. 复杂度边界

n = 文件字节数，S = Slot 数，F = 受管文件数，d = 路径段数，T = Target 数。

| 操作 | 时间 | 空间 | 说明 |
|---|---|---|---|
| JSON5 扫描 / 遍历 | O(n) | O(1)（递归深度 O(d)） | 只读字节偏移，不建 AST |
| JSON5 归一化 | O(n) | O(n) | 输出严格 JSON；重复 key 检测小对象用切片，>32 键改用 map |
| 记录按键比较 `KeyEqual` | O(key) | O(1) | 无转义时按字节比较，不分配字符串 |
| JSON 路径定位 | O(n·d) 最坏 | O(1) 额外 | 每层对象扫描一次；数组选择器可能多次尝试 |
| pattern 定位 | O(n) | O(k)（k 处命中） | suffix 缺失即结束，消除重复扫描尾部的 O(n²) 最坏情况 |
| inline 标记定位 | O(n) | O(k)（k 处标记） | 线性查找 `{facts.<key>:…}`，多次出现共享 Slot |
| 事实文件解析 | O(n) | O(n) | 严格 JSON 走 `json.Valid` 后仍做重复 key 检查 |
| 事实文件写回 | O((Facts+Targets) log Targets + n) | O(n) | 规范形排序 + 原子写 |
| check 全量 | O(Σ_files (read + T_file·size_file)) | **O(最大单文件 + S)** | 逐文件分组处理，处理完立即释放文件内容（引擎缓存清空，测试 `TestRunReleasesFileCache`） |
| sync 写入 | O(Σ_drift size) + O(rename) | O(Σ_drift 原内容) | 两阶段提交；为回滚保留 drift 文件原内容 |
| 配置锁 | O(1) | O(1) | Unix `flock` / Windows `LockFileEx` 轮询，锁文件在系统临时目录 |

上界约束（由校验与保护清单保证）：单文件 ≤ 2 MiB；pattern 文件 ≤ 1 MiB、模板 ≤ 256 字符；
单次定位只返回有限命中（歧义即 blocked）；不建立常驻缓存或索引。

## 4. 核查控制（verification controls）

| 控制项 | 命令 | 触发 |
|---|---|---|
| 格式 | `gofmt -l cmd internal` | 本地 / CI |
| 静态检查 | `go vet ./...` | 本地 / CI |
| 单元 + 黄金用例 | `go test ./...` | 本地 / CI |
| 依赖方向 | `go test ./internal/archtest` | `go test ./...` / CI |
| 竞态 | `go test -race ./...` | CI |
| 模糊测试 | `go test -run '^$' -fuzz=FuzzNormalize -fuzztime=10s ./internal/json5` 等 | CI |
| 复杂度基线 | `make bench` | 本地/评审，不做硬性阈值（避免抖动） |
| Schema 一致性 | `make schema-check`（同时由 `go test` 覆盖） | 本地 / CI |
| 覆盖率门禁 | `make cover-check`（internal 总覆盖率 ≥75%） | 本地 / CI（verify） |
| 仓库文档事实 | `make facts-check`（或 `make verify` 中的 `facts check`） | 本地 / CI |
| 失败注入 | `go test ./internal/write`（create/write/fsync/rename/rollback 注入） | 本地 / CI |
| 平台运行 | `go test ./...`（macOS / Windows CI job） | CI |
| Windows 锁 | `LockFileEx`；`internal/config/lock_windows.go` | Windows CI |
| 版本注入 | `make verify` | 本地 / CI / release |
| 交叉编译 | `make cross` | CI / release |
| 依赖零第三方 | `go.mod` 无 require、`go list -m all` 仅模块自身 | 评审 |

功能变化核查：所有行为（命令/标志/错误码/JSON 字段/文本措辞）都有黄金用例或单元断言；
重构不得修改 `testdata/` 的期望输出。

## 5. 结构与复杂度维护规则

1. **功能克制**：不新增功能；确需新增时先更新 TASK/README/USER_GUIDE/CHANGELOG 并升版。
2. **依赖单向**：只允许从上表的下层指向上层被允许的边；新增 import 先跑 `archtest`。
3. **文件职责单一**：单个实现文件超过约 400 行时优先拆分，不允许把多种职责混在一个函数里。
4. **热点必须有界**：任何扫描必须声明上界（文件大小/模板长度/目标数量）与最坏复杂度；
   引入潜在 O(n²) 的循环必须给出终止/退出条件（如 pattern 的 suffix 缺失直接结束）。
5. **空间有界**：逐文件处理大文件时不得在整个过程保留内容；写入需要回滚时明确保留范围。
6. **可核查**：新增复杂度/空间保证需配测试或基准（`bench_test.go`、白盒测试）。
