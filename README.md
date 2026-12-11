# factcli

[![ci](https://github.com/caseSHY/factcli/actions/workflows/ci.yml/badge.svg)](https://github.com/caseSHY/factcli/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/caseSHY/factcli?label=release)](https://github.com/caseSHY/factcli/releases)
[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8)](https://go.dev)
[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**Deterministic Fact Synchronization CLI.**

`factcli` 保证仓库里同一个事实（版本号、API 地址、品牌色……）在所有出现的位置逐字节一致。
唯一权威值写在仓库根的事实文件（默认 **`facts.json5`**，JSON5 语法、可写注释）里，
每条 Target 声明“哪个文件的哪个位置对应哪个事实”；`check` 判定，`sync` 只替换目标值的字节区间。

> 📖 **完整用户手册：[docs/USER_GUIDE.md](docs/USER_GUIDE.md)** — 安装、JSON5 事实文件、
> 九个命令的每个参数、定位器语法、判定与退出码、JSON / Hook 契约、Agent 集成、FAQ。

- **零格式损失**：不重新序列化目标文件。注释、缩进、key 顺序、引号风格、BOM、CRLF 原样保留。
- **安全写入**：`sync` 采用两阶段提交（全部临时文件就绪后统一 rename，失败回滚；
  **不承诺进程崩溃/断电后的自动恢复**），受管路径不得是 `.git/` 等版本库元数据。
- **判定可枚举**：每个位置只会是 `ok` / `drift` / `blocked`，对应退出码 `0` / `1` / `2`。
- **只读默认**：只有 `sync` 写目标文件；维护命令只改事实文件。
- **零依赖**：Go 1.22+，仅标准库；单一静态二进制，无常驻进程、无缓存、无网络。
- **支持平台**：macOS / Linux / Windows（arm64 / amd64）；Windows 使用 LockFileEx 进程锁。

版本：`0.0.11.a`（版本策略见下）。

---

## 安装

预编译产物见 [GitHub Releases](https://github.com/caseSHY/factcli/releases)，命名 `facts-<os>-<arch>`；
Windows 为 `.exe` 并提供含 exe 的 zip 包；附 `SHA256SUMS`。

Go 安装（需要 Go 1.22+）：

```sh
go install github.com/caseSHY/factcli/cmd/facts@latest
```

从源码构建：

```sh
make build                 # 产物 dist/facts
# 或
go build -trimpath -ldflags "-s -w -X main.version=0.0.11.a" -o dist/facts ./cmd/facts
```

跨平台交叉编译（全部 `CGO_ENABLED=0`，静态单文件）：

```sh
make cross                 # dist/facts-{darwin,linux,windows}-{arm64,amd64}（Windows 带 .exe）
```

---

## 快速开始

仓库根创建事实文件 `facts.json5`（JSON5 允许注释）：

```json5
{
  version: 1,
  facts: {},
  targets: [],
}
```

然后：

```sh
# 1. 定义事实
facts set app.version=2.4.0

# 2. 登记文件位置（文本文件默认推断 inline；只登记不写目标文件）
facts attach package.json --fact app.version --path version
facts attach README.md --fact app.version --append
# --append 会在 README 末尾追加：<!-- {facts.app.version:2.4.0} -->

# 3. 检查与修复
facts check
facts sync
```

`sync` 之后再次 `sync` 必须是零字节变化：

```
$ facts check
drift    package.json#version  "1.9.0" → "2.4.0"
1 slots: 1 drift

$ facts sync
1 slot written across 1 file      # 写入后自动复核，无需再手动 check

$ facts check
all consistent
```

---

## 事实文件 `facts.json5`

- **默认文件名 `facts.json5`**，兼容旧名 `facts.json`；从当前目录向上查找，
  每个目录先 `facts.json5` 后 `facts.json`。
- **JSON5 语法**：`//` 与 `/* */` 注释、无引号 key、单引号、尾逗号、BOM、数字分隔符/十六进制。
- **严格 JSON 与 JSON5 都会检测重复 key**（`E_CONFIG`）；事实值禁止换行与控制字符。
- **`--config <file>`**：显式指定标准事实文件（命令任意位置可用），仓库根 = 该文件所在目录。
- `set` / `unset` / `attach` / `detach` 重写事实文件时**保留文件头、条目上方与行尾注释**
  （按规范形重新排序/缩进，无法归属的游离注释不保证保留）；`check` / `sync` / `get` / `list`
  从不改写事实文件。维护命令对事实文件加进程级排他锁，避免多 Agent 并发丢更新。
- 规范形：`facts` 按 key 升序，`targets` 按 `(file, fact, locator)` 升序，2 空格缩进、LF、结尾换行。
- 校验失败一律 `E_CONFIG`（退出 2），不做部分写入；值形似密钥直接拒绝。

```json5
{
  version: 1,
  facts: {
    'app.version': "2.4.0",
    'app.apiBase': "https://api.globex.com",
    build.retries: 3,
    feature.newHome: true,
  },
  targets: [
    { fact: 'app.version', file: 'package.json', format: 'json', path: 'version' },
    { fact: 'app.version', file: 'AppScope/app.json5', format: 'json5', path: 'app.versionName' },
    { fact: 'app.apiBase', file: 'entry/src/main/resources/base/element/string.json',
      format: 'json', path: 'string[api_base].value' },
    { fact: 'app.version', file: 'README.md', format: 'inline' },
    { fact: 'app.version', file: 'docs/conf.py', format: 'pattern', pattern: 'version = "*"' },
  ],
}
```

字段、校验与规范形细节见 [用户手册 §4](docs/USER_GUIDE.md#4-事实文件-factsjson5)。

---

## 命令

| 命令 | 作用 | 写入 |
|---|---|---|
| `check` | 判定并报告 | 否 |
| `sync` | 修复 `drift`；存在 `blocked` 时整体不写 | 目标文件 |
| `get` | 查一个事实及其各文件状态 | 否 |
| `list` | 列出事实或受管文件 | 否 |
| `set` | 新增或更新事实（upsert） | 事实文件 |
| `unset` | 删除事实 | 事实文件 |
| `attach` | 登记文件定位关系（可选立即预检/追加/修复） | 事实文件（`--append`/`--sync` 额外写目标文件） |
| `detach` | 移除文件定位关系，绝不改目标文件 | 事实文件 |
| `describe` | 输出工具能力与约束 | 否 |

全局选项：`--config <file>` 指定标准事实文件，`--help/-h` 查看用法，`--version/-V` 查看版本。
其余参数、示例与输出格式见 [用户手册 §5 命令参考](docs/USER_GUIDE.md#5-命令参考)。

```
facts check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
facts sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
facts get     <key> [--json]
facts list    [--files] [--json]
facts set     <key>=<value> [--type string|number|boolean] [--dry-run] [--json]
facts unset   <key> [--cascade] [--dry-run] [--json]
facts attach  <file> --fact <key> [--format json|json5|inline|pattern|auto]
              [--path …] [--pattern …] [--replace] [--append] [--sync]
              [--dry-run] [--json]
facts detach  <file> [--fact <key>] [--dry-run] [--json]
facts describe [--json]
```

### 定位方式

| 方式 | 适用 | 示例 |
|---|---|---|
| JSON/JSON5 路径 | `package.json`、`app.json5`、`element/*.json` | `version`、`app.versionName`、`string[api_base].value` |
| 内联事实标记（默认推荐） | 任意文本（Markdown/代码/配置） | `{facts.app.version:2.4.0}`、`{facts.color.mainColor:#007AFF}` |
| 单星通配符 | 无结构、无注释的纯文本 | `APP_VERSION=*`、`Copyright (c) *` |

一个 Target 只用一种方式；定位必须唯一，歧义即 `blocked`。

---

## 判定与退出码

| 状态 | 含义 | 退出码 |
|---|---|---|
| `ok` | 文件值 == 事实值 | 0 |
| `drift` | 不一致，可安全修复 | 1 |
| `blocked` | 无法安全处理，需要人 | 2 |

`blocked.code`：`missing` / `ambiguous` / `tampered` / `protected` / `encoding` / `too_large`。
保护清单（锁文件、生成物、依赖目录、版本库元数据 `.git/` `.hg/` `.svn/`、二进制、>2 MiB、
符号链接逃逸）命中即阻断，不静默跳过。
`sync` 的退出码取写入前的状态；`--require-clean` 基于 `git show HEAD:<file>` 保护人工修改。

细节见 [用户手册 §7](docs/USER_GUIDE.md#7-判定退出码与保护清单) 与
[§10](docs/USER_GUIDE.md#10-git-保护--require-clean)。

---

## JSON 输出与 Agent / Hook 集成

`check` / `sync`（单行紧凑 JSON）：

```json
{"schema":1,"tool":"facts","version":"0.0.11.a","command":"check","ok":false,
 "summary":{"ok":1,"drift":2,"blocked":1},
 "slots":[
  {"id":"package.json#version","state":"drift","fact":"app.version","file":"package.json",
   "format":"json","locator":"version","lossy":false,"from":"\"1.9.0\"","to":"\"2.4.0\"","next":"facts sync"},
  {"id":"docs/conf.py#pattern","state":"blocked","code":"ambiguous","hint":"命中 2 处","next":null}]}
```

`--hook` 时一致则 stdout 为空，否则输出单行决策：

```json
{"schema":1,"decision":"block","code":"drift","reason":"3 slots drifted","fix":"facts sync"}
```

Agent 工作流：

```
facts describe --json          # 一次性获取能力与限制（含 --config 与默认文件）
facts check --paths <edited...> --json
  exit 0 → 继续
  exit 1 → facts sync --paths <edited...>
  exit 2 → 停止，把 slots[].hint 报告给人
facts check --hook             # 收尾/提交前闸门
```

factcli 不修改 GAF 的 Node 状态，不负责 SPEC / Scope / 权限；GAF 决定应该做什么，
Agent 决定如何理解和执行，factcli 保证约定的事实在文件中保持一致。

---

## 开发

```sh
make vet        # go vet ./...
make test       # go test ./...（黄金用例 + 单元测试）
make race       # 竞态检测
make fuzz       # JSON5/定位器模糊测试
make arch       # 内部包依赖方向核查
make bench      # 复杂度/性能基线
make cross      # 4 平台交叉编译
make verify     # 校验 describe --json 版本与 ldflags 注入一致
```

性能（Apple M2，`go test -run '^$' -bench . -benchmem ./internal/check`，
50 个 JSON 文件 / 500 个 Slot）：

| 基准 | 结果 |
|---|---|
| 完整判定 `BenchmarkCheck`（50 文件 / 500 Slot） | ≈ 1.58 ms/op，351 KB/op，3.6k allocs/op |
| 配置加载 `BenchmarkConfigLoad`（500 Target） | ≈ 0.76 ms/op，580 KB/op，6.1k allocs/op（含重复 key 检查） |
| JSON 路径定位（1 MiB） | ≈ 0.95 ms，约 1.1 GB/s，2 次分配 |
| pattern 最坏情况（1 MiB 大量前缀、无 suffix） | ≈ 15 µs（O(n) 扫描） |
| CLI `facts check --json`（含进程启动，500 Slot） | ≈ 6.5 ms |
| CLI `facts describe --json` | ≈ 3.9 ms |

实现要点：单次字节区间定位、不建 AST；JSON5 引擎同时服务定位与配置解析；严格 JSON
配置跳过归一化；文件只打开一次、符号链接目录解析缓存；仅 drift 文件计算哈希；
check 逐文件处理并及时释放文件内容（空间上界 O(最大文件 + Slot)）；pattern 定位线性扫描。
复杂度与空间边界见 [架构与复杂度说明](docs/ARCHITECTURE.md)。

模块 `go.mod` 无任何 `require`；Go 1.22+。

本仓库自身也用 factcli 管理重复事实：根目录 [facts.json5](facts.json5) 的
`project.version` 是版本权威源，`make verify` 会构建并执行 `facts check` 校验文档与
`internal/version/version.go` 是否一致。

### 工程质量

**当前阶段功能冻结**：只做结构、复杂度与工程治理，不新增命令/标志/行为。
架构、依赖方向与复杂度边界见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

- 版本号唯一来源 `internal/version/version.go`；Makefile、测试、CI、release 均从它或 tag 派生。
- CI：Go 1.22 + stable 双版本 vet/test、`-race`、JSON5/定位器/配置解析 fuzz、
  覆盖率 ≥75% 门禁、Schema 一致性、四平台交叉编译、macOS 运行 smoke；
  release 工作流校验 tag 与版本源一致后构建并上传产物。
- 工程文档：[CHANGELOG.md](CHANGELOG.md) · [CONTRIBUTING.md](CONTRIBUTING.md) ·
  [SECURITY.md](SECURITY.md) · [JSON Schema](schema/facts.schema.json) ·
  [pre-commit 示例](examples/pre-commit-config.yaml) · [English README](README.en.md)

### 项目结构

```
cmd/facts/          入口：装配、退出码、版本注入点
internal/
  cli/              命令、标志、退出码；maintain.go 为维护命令
  config/           事实文件解析（JSON5）、校验、规范形写回
  json5/            JSON5 引擎：扫描、遍历、归一化（定位与配置共用）
  model/            Fact / Target / Slot / Span / State
  locate/           json.go · pattern.go · inline.go · comment.go
  check/            统一状态判定与保护清单
  write/            区间拼接 + fsync/rename 原子写
  report/           text / JSON 渲染
  vcs/              --require-clean 所需的 Git 基线
  errs/             稳定错误码
testdata/           黄金用例
docs/               设计文档、用户手册、早期原型
facts.json5         本仓库自身的文档事实（版本号等，dogfooding）
```

---

## 版本策略

版本号形如 `0.0.x.a`（当前 `0.0.11.a`）。发布后**只允许修改 `x` 位的数字**
（例如 `0.0.1.a` → `0.0.2.a`，每次只增大 x 位）。

`facts describe --json` 的 `version` 与 `-ldflags -X main.version` 注入值一致；
发布 tag 与二进制注入版本相同。版本号权威事实是本仓库根目录 `facts.json5` 的
`project.version`，由 `facts sync` 写入 `internal/version/version.go` 与文档；
升版流程见 [CONTRIBUTING.md](CONTRIBUTING.md#版本号)。

**兼容性策略**：除非明确声明兼容性要求，本项目按破坏性升级处理；破坏性变更记入
[CHANGELOG.md](CHANGELOG.md)，不保留旧语法回退（例如 0.0.9.a 移除了 marker 定位器）。

## 文档

- [用户手册（完整）](docs/USER_GUIDE.md)
- [English README](README.en.md)
- [设计文档 2.0](docs/DESIGN.md)
- [实现任务书](docs/TASK.md)
- [架构与复杂度说明](docs/ARCHITECTURE.md)
- [外部改进方案处置记录](docs/DECISIONS.md)
- [已知偏差与实现决定](TODO.md)
- [路线图](docs/ROADMAP.md)
- [示例仓库](examples/basic)

## License

MIT
