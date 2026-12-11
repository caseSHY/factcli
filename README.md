# factcli

[![ci](https://github.com/caseSHY/factcli/actions/workflows/ci.yml/badge.svg)](https://github.com/caseSHY/factcli/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/caseSHY/factcli?label=release)](https://github.com/caseSHY/factcli/releases)
[![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8)](https://go.dev)
[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

**Deterministic Fact Synchronization CLI.**

`factcli` 保证仓库里同一个事实（版本号、API 地址、品牌色……）在所有出现的位置逐字节一致。
唯一权威值写在仓库根的 `facts.json`，每条 Target 声明“哪个文件的哪个位置对应哪个事实”；
`check` 判定，`sync` 只替换目标值的字节区间。

- **零格式损失**：不重新序列化文件。注释、缩进、key 顺序、引号风格、BOM、CRLF 原样保留。
- **判定可枚举**：每个位置只会是 `ok` / `drift` / `blocked`，对应退出码 `0` / `1` / `2`。
- **只读默认**：只有 `sync` 写目标文件；维护命令只改 `facts.json`。
- **零依赖**：Go 1.22+，仅标准库；单一静态二进制，无常驻进程、无缓存、无网络。

版本：`0.0.1.a`（版本策略见下）。

---

## 安装

预编译产物见 [GitHub Releases](https://github.com/caseSHY/factcli/releases)，命名 `facts-<os>-<arch>`。

从源码构建：

```sh
make build                 # 产物 dist/facts
# 或
go build -trimpath -ldflags "-s -w -X main.version=0.0.1.a" -o dist/facts ./cmd/facts
```

跨平台交叉编译（全部 `CGO_ENABLED=0`，静态单文件）：

```sh
make cross                 # dist/facts-{darwin,linux}-{arm64,amd64}
```

---

## 快速开始

仓库根先放一个最小配置：

```json
{
  "version": 1,
  "facts": {},
  "targets": []
}
```

然后：

```sh
# 1. 定义事实
facts set app.version=2.4.0

# 2. 登记文件位置（自动推断格式，只登记不写目标文件）
facts attach package.json --fact app.version --path version
facts attach README.md --fact app.version --append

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
1 slot written across 1 file

$ facts check
all consistent
```

---

## 配置文件 `facts.json`

仓库根、UTF-8 无 BOM、LF、2 空格缩进。可以手改，也可以由维护命令改；二者产出同一规范形：
`facts` 按 key 升序，`targets` 按 `(file, fact, locator)` 升序，文件结尾一个换行。

```json
{
  "version": 1,
  "facts": {
    "app.apiBase": "https://api.globex.com",
    "app.version": "2.4.0",
    "build.retries": 3,
    "feature.newHome": true
  },
  "targets": [
    { "fact": "app.version", "file": "package.json", "format": "json", "path": "version" },
    { "fact": "app.version", "file": "AppScope/app.json5", "format": "json5", "path": "app.versionName" },
    { "fact": "app.apiBase", "file": "entry/src/main/resources/base/element/string.json",
      "format": "json", "path": "string[api_base].value" },
    { "fact": "app.version", "file": "README.md", "format": "marker" },
    { "fact": "app.version", "file": "docs/conf.py", "format": "pattern", "pattern": "version = \"*\"" }
  ]
}
```

| 字段 | 必需 | 规则 |
|---|---|---|
| `version` | 是 | 必须是整数 `1` |
| `facts` | 是 | 扁平映射；key 为字母数字与 `.`；值只能是 string / number / bool；值不得含换行 |
| `targets[].fact` | 是 | 必须存在于 `facts` |
| `targets[].file` | 是 | 相对仓库根、`/` 分隔；不得越出仓库根 |
| `targets[].format` | 是 | `json` / `json5` / `marker` / `pattern` |
| `targets[].path` | json/json5 必需 | 见下文“结构路径” |
| `targets[].marker` | 否 | 默认等于 `fact` |
| `targets[].pattern` | pattern 必需 | 恰好一个 `*`，≤ 256 字符 |
| `targets[].encode` | 否 | `json` / `raw`；默认 json/json5→`json`，marker/pattern→`raw` |

校验失败一律 `E_CONFIG`（退出 2），不执行任何写入。值形如密钥（`AKIA`、`ghp_`、`gho_`、
`sk-` 前缀，或包含 `-----BEGIN ` 与 `PRIVATE KEY-----`）直接拒绝。

---

## 命令

| 命令 | 作用 | 写入 |
|---|---|---|
| `check` | 判定并报告 | 否 |
| `sync` | 修复 `drift`；存在 `blocked` 时整体不写 | 目标文件 |
| `get` | 查一个事实及其各文件状态 | 否 |
| `list` | 列出事实或受管文件 | 否 |
| `set` | 新增或更新事实（upsert） | `facts.json` |
| `unset` | 删除事实 | `facts.json` |
| `attach` | 登记文件定位关系（可选立即预检/追加/修复） | `facts.json`（`--append`/`--sync` 额外写目标文件） |
| `detach` | 移除文件定位关系，绝不改目标文件 | `facts.json` |
| `describe` | 输出工具能力与约束 | 否 |

```
facts check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
facts sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
facts get     <key> [--json]
facts list    [--files] [--json]
facts set     <key>=<value> [--type string|number|boolean] [--dry-run] [--json]
facts unset   <key> [--cascade] [--dry-run] [--json]
facts attach  <file> --fact <key> [--format json|json5|marker|pattern|auto]
              [--path …] [--pattern …] [--marker …] [--replace] [--append] [--sync]
              [--dry-run] [--json]
facts detach  <file> [--fact <key>] [--dry-run] [--json]
facts describe [--json]
```

在仓库任意子目录运行均可（向上查找最近的 `facts.json`）。

### 典型调用

```sh
# 检查
facts check --json
facts check --paths package.json --json

# 修复（--require-clean：受管区间自 HEAD 后被手改则 blocked: tampered）
facts sync --require-clean

# 查询
facts get app.version
facts list --files

# 维护
facts set app.version=2.5.0
facts unset app.apiBase --cascade
facts attach AppScope/app.json5 --fact app.version --path app.versionName
facts attach CHANGELOG.md --fact app.version --append
facts detach legacy/old.md

# 能力清单
facts describe --json
```

---

## 定位器

一个 Target 只用一种定位方式：**路径 > 标记 > 通配符**。歧义即错误，不做模糊匹配。

### 结构路径（json / json5）

```
path     = segment { "." segment }
segment  = key [ selector ]
selector = "[" ( name | "#" index | key "=" value ) "]"
```

| 写法 | 语义 |
|---|---|
| `a.b.c` | 逐层进入对象 |
| `arr[api_base]` | 匹配元素 `name` 字段 == `api_base`；元素是字符串时匹配其值 |
| `arr[k=v]` | 显式字段匹配 |
| `arr[#2]` | 显式下标 |

扫描器只定位、不构建 AST：跳过 `//` 与 `/* */` 注释，支持无引号 key、单引号、尾逗号、
跨行值、BOM；字符串内的转义不误判边界。

### 标记（marker）

语法固定 `[名字]值[/名字]`，整体位于注释内：

| 文件类型 | 注释符 | 示例 |
|---|---|---|
| `.md` `.html` `.htm` `.xml` `.svg` `.vue` | `<!-- -->` | `<!--[app.version]-->2.4.0<!--[/app.version]-->` |
| `.js` `.ts` `.ets` `.jsx` `.java` `.kt` `.rs` `.go` `.c` `.cpp` `.cs` `.swift` `.php` | `//` | `// [app.version]2.4.0[/app.version]` |
| `.py` `.rb` `.sh` `.yaml` `.yml` `.toml` `.ini` `.conf` `.properties` `.mk` `Dockerfile` `Makefile` | `#` | `# [app.version]2.4.0[/app.version]` |

同一名字可出现多对，共用同一 Slot，全部必须一致。值不跨行；只替换值，注释符与方括号原样保留。

### 通配符（pattern）

模板中恰好一个 `*`，其余为字面量：

| 模板 | 命中 | 捕获 |
|---|---|---|
| `APP_VERSION=*` | `APP_VERSION=1.9.0` | `1.9.0` |
| `version = "*"` | `version = "2.4.0"` | `2.4.0` |
| `Copyright (c) *` | `Copyright (c) 2020-2026` | `2020-2026` |

匹配唯一才继续（0 处 `missing`，多处 `ambiguous`）；报告恒带 `lossy: true`。

---

## 判定与退出码

| 状态 | 含义 | 退出码 |
|---|---|---|
| `ok` | 文件值 == 事实值 | 0 |
| `drift` | 不一致，可安全修复 | 1 |
| `blocked` | 无法安全处理，需要人 | 2 |

抢占顺序：存在 `blocked` → 2；否则存在 `drift` → 1；否则 0。
`sync` 的退出码取写入前的状态（第一次修复返回 1，再次 `sync` 返回 0）。

`blocked.code`：

| code | 触发 |
|---|---|
| `missing` | 定位不到（路径不存在 / 无标记 / 通配无命中 / 文件不存在） |
| `ambiguous` | 命中多处、重复 key、标记不成对或嵌套、JSON5 结构无法解析 |
| `tampered` | `--require-clean` 下受管区间自 HEAD 后被改 |
| `protected` | 锁文件、生成物、依赖目录、二进制、符号链接逃逸 |
| `encoding` | 非 UTF-8 |
| `too_large` | 文件超过 2 MiB |

比较规则：字符串逐字节相等（marker 值先 `TrimSpace`）；数字按数值比较
（`1000000` 与 `1_000_000` 相等）；布尔严格相等。

### 保护清单

锁文件（`package-lock.json` `pnpm-lock.yaml` `yarn.lock` `poetry.lock` `Pipfile.lock`
`uv.lock` `Cargo.lock` `go.sum` `composer.lock` `Gemfile.lock`）、生成物（前 5 行含
`@generated` / `DO NOT EDIT` / `Code generated by` / `此文件由`）、依赖目录
（`node_modules/` `vendor/` `.venv/` `Pods/` `third_party/`）、二进制（前 8 KiB 含 NUL）、
超过 2 MiB、越界路径。命中即 `blocked`，不静默跳过。

---

## JSON 输出与 Agent / Hook 集成

`check` / `sync`（单行紧凑 JSON）：

```json
{"schema":1,"tool":"facts","version":"0.0.1.a","command":"check","ok":false,
 "summary":{"ok":1,"drift":2,"blocked":1},
 "slots":[
  {"id":"package.json#version","state":"drift","fact":"app.version","file":"package.json",
   "format":"json","locator":"version","lossy":false,"from":"\"1.9.0\"","to":"\"2.4.0\"","next":"facts sync"},
  {"id":"docs/conf.py#pattern","state":"blocked","code":"ambiguous","hint":"命中 2 处","next":null}]}
```

`slots` 只含非 `ok`；`from`/`to` 是原始 token（含引号）。`--hook` 时一致则 stdout 为空，
否则输出单行决策：

```json
{"schema":1,"decision":"block","code":"drift","reason":"3 slots drifted","fix":"facts sync"}
```

Agent 工作流：

```
facts describe --json          # 一次性获取能力与限制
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
make test       # go test ./...（含 testdata 黄金用例）
make cross      # 4 平台交叉编译
```

每项行为的可执行规格在 `docs/TASK.md`；设计说明在 `docs/DESIGN.md`。
黄金用例位于 `testdata/<case>/`（`input/` + `cmd` + `want.exit` + `want.stdout` + `want/`）。
12 个验收用例：

```
check_clean  check_drift  check_missing  check_ambiguous_marker
check_protected_lockfile  sync_idempotent  sync_dry_run  sync_preserves_format
attach_append  detach_keeps_file  unset_in_use  require_clean_tampered
```

模块 `go.mod` 无任何 `require`；Go 1.22+。

---

## 版本策略

版本号形如 `0.0.x.a`。发布后**只允许修改 `x` 位的数字**（例如 `0.0.1.a` → `0.0.2.a`）。
`facts describe --json` 的 `version` 与 `-ldflags -X main.version` 注入值一致；
发布 tag 与二进制注入版本相同。

升级 `x` 时需要同步修改的位置：

1. `cmd/facts/main.go` 的默认 `version`
2. `Makefile` 的 `VERSION`
3. `.github/workflows/ci.yml` 中 `make verify ... VERSION=`
4. `.github/workflows/release.yml` 从 tag 自动取版本，无需修改
5. `internal/cli/golden_test.go` 的 `testVersion`
6. `README.md` 中的版本与示例

然后 `make vet test cross verify`，提交，打 `v<version>` tag 并推送；release workflow 会构建并上传四平台产物。

## 仓库结构

```
cmd/facts/          入口：装配、退出码、版本注入点
internal/
  cli/              命令、标志、退出码；maintain.go 为维护命令
  config/           facts.json 解析、校验、规范形写回
  model/            Fact / Target / Slot / Span / State
  locate/           json.go · marker.go · pattern.go
  check/            统一状态判定与保护清单
  write/            区间拼接 + fsync/rename 原子写
  report/           text / JSON 渲染
  vcs/              --require-clean 所需的 Git 基线
  errs/             稳定错误码
testdata/           黄金用例
docs/               设计文档与早期原型
```

依赖方向：`cli → check|config|write|report|vcs → model`；`model` 不依赖任何内部包。

## 已知偏差与未覆盖问题

见 [TODO.md](TODO.md)（按 TASK 要求记录所有 TASK 未规定或本文档与实现存在解释差异的项）。

## License

MIT
