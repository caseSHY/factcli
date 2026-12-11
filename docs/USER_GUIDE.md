# factcli 用户手册

适用版本：`0.0.8.a`　|　工具名：`facts`　|　仓库：<https://github.com/caseSHY/factcli>

本手册覆盖 factcli 的全部使用方式：安装、事实文件格式（JSON5）、九个命令、三种定位器、
判定与退出码、JSON / Hook 输出契约、写作与 Git 保护、Agent 集成、性能与常见问题。

目录

1. [它解决什么问题](#1-它解决什么问题)
2. [安装与校验](#2-安装与校验)
3. [五分钟上手](#3-五分钟上手)
4. [事实文件 facts.json5](#4-事实文件-factsjson5)
5. [命令参考](#5-命令参考)
6. [定位器](#6-定位器)
7. [判定、退出码与保护清单](#7-判定退出码与保护清单)
8. [输出契约（文本 / JSON / Hook）](#8-输出契约文本--json--hook)
9. [维护工作流](#9-维护工作流)
10. [Git 保护：--require-clean](#10-git-保护--require-clean)
11. [Agent 与 GAF / Hook 集成](#11-agent-与-gaf--hook-集成)
12. [安全模型](#12-安全模型)
13. [性能](#13-性能)
14. [常见问题](#14-常见问题)
15. [版本策略](#15-版本策略)

---

## 1. 它解决什么问题

一个值（应用版本号、API 地址、版权年份……）往往同时出现在多个文件里。权威值只有一个，
副本会漂移。factcli 的做法是：

1. 在仓库根的**事实文件**里写唯一权威值（Fact）；
2. 用 **Target** 声明“哪个文件的哪个位置对应哪个事实”；
3. `check` 判定每个位置是 `ok` / `drift` / `blocked`；
4. `sync` 只替换目标值的字节区间，注释、缩进、key 顺序、引号风格、BOM、CRLF 全部原样保留。

它**不负责**：理解业务、分析代码依赖、决定修改哪些模块、生成文件、双向同步、格式化。
它不是项目知识库、代码索引器或 Agent 记忆系统。

```
facts.json5 ──► Target ──► 定位器 ──► Span
                                        │
                   解码后的文件值 ≟ 事实值
                                        │
                    ok ◄───────────────► drift ──► sync（安全字节替换）
```

---

## 2. 安装与校验

### 2.1 预编译产物

从 [Releases](https://github.com/caseSHY/factcli/releases) 下载对应平台：

| 平台 | 文件 |
|---|---|
| macOS Apple Silicon | `facts-darwin-arm64` |
| macOS Intel | `facts-darwin-amd64` |
| Linux x86_64 | `facts-linux-amd64` |
| Linux arm64 | `facts-linux-arm64` |

```sh
chmod +x facts-darwin-arm64
mv facts-darwin-arm64 /usr/local/bin/facts   # 或任意 PATH 目录
facts describe                               # 验证可执行
```

同一 release 附带 `SHA256SUMS`：

```sh
shasum -a 256 -c SHA256SUMS   # 需与二进制同目录
```

全部产物 `CGO_ENABLED=0` 编译，Linux 二进制为静态链接单文件。

### 2.2 从源码构建

要求 Go 1.22+（仅标准库，无第三方依赖）。

```sh
git clone https://github.com/caseSHY/factcli.git
cd factcli
make build                  # dist/facts（版本取自 Makefile）
make cross                  # 四个平台交叉编译到 dist/
make vet test               # go vet ./... && go test ./...
```

手动构建：

```sh
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.version=0.0.8.a" \
  -o dist/facts ./cmd/facts
```

`-X main.version` 注入的版本必须与 `facts describe --json` 的 `version` 一致。

---

## 3. 五分钟上手

在仓库根创建 `facts.json5`：

```json5
// 唯一权威事实文件（JSON5，可写注释）
{
  version: 1,
  facts: {},
  targets: [],
}
```

登记事实与文件位置：

```sh
$ facts set app.version=2.4.0
app.version = "2.4.0"

$ facts attach package.json --fact app.version --path version
attached package.json#version  drift

$ facts attach README.md --fact app.version --append
attached README.md#app.version  ok
```

检查与修复：

```sh
$ facts check
drift    package.json#version  "1.9.0" → "2.4.0"
2 slots: 1 ok, 1 drift

$ facts sync
1 slot written across 1 file

$ facts check
all consistent
```

再次 `sync` 必须是零字节变化（幂等）。`facts attach` 不指定 `--append/--sync` 时
只登记、只预检，不修改目标文件。

---

## 4. 事实文件 facts.json5

### 4.1 文件位置与发现顺序

- 默认文件名：**`facts.json5`**（JSON5，推荐）；兼容旧名 **`facts.json`**。
- 不带 `--config` 时，从当前目录**逐级向上**查找，每个目录先找 `facts.json5`，再找 `facts.json`，
  找到即停。因此可以在仓库任意子目录运行。
- `--config <file>` 显式指定标准事实文件（可写在命令任意位置），此时**仓库根 = 该文件所在目录**，
  Target 的相对路径都相对于它解析。文件必须存在。
- `describe` 不需要事实文件；`--config` 对它无意义（会被忽略）。

```sh
facts check --config ci/facts.json5
facts set --config facts.json5 app.version=2.5.0
facts attach --config=build/facts.json5 package.json --fact app.version --path version
```

同一时刻只使用一个事实文件；多个事实文件请分别在对应目录或显式 `--config` 调用。

`describe --json` 会报告该能力：

```json
"config": {
  "flag": "--config",
  "default": "facts.json5",
  "candidates": ["facts.json5", "facts.json"]
}
```

### 4.2 JSON5 语法

事实文件按 JSON5 解析：

- `//` 行注释、`/* */` 块注释；
- 无引号 key（`version: 1`）、单引号字符串；
- 尾逗号；
- 数字分隔符与十六进制等（读入后规范化为 JSON 数字）；
- UTF-8 BOM；
- 重复 key → `E_CONFIG`（不静默取最后一个）。

`check` / `sync` / `get` / `list` / `describe` **从不改写**事实文件；
`set` / `unset` / `attach` / `detach` 会按**规范形**重写（见 §4.5）。

### 4.3 Schema

```json5
{
  version: 1,
  facts: {
    'app.version': "2.4.0",
    'app.apiBase': "https://api.globex.com",
    'build.retries': 3,
    'feature.newHome': true,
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

| 字段 | 必需 | 规则 |
|---|---|---|
| `version` | 是 | 必须是整数 `1` |
| `facts` | 是 | 扁平映射；key 匹配 `^[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`；值只能是 string / number / bool；值不得含换行 |
| `targets[].fact` | 是 | 必须存在于 `facts` |
| `targets[].file` | 是 | 相对仓库根（事实文件所在目录）的路径，`/` 分隔；不得越出仓库根 |
| `targets[].format` | 是 | `json` / `json5` / `marker` / `pattern` / `inline` |
| `targets[].path` | json/json5 必需 | 结构路径，见 §6.1 |
| `targets[].marker` | 否 | marker 名字，默认等于 `fact` |
| `targets[].pattern` | pattern 必需 | 恰好一个 `*`，≤ 256 字符 |
| `targets[].encode` | 否 | `json` / `raw`；默认 json/json5→`json`，inline/marker/pattern→`raw` |

其它规则：

- 同一 fact 可被多个 Target 引用；同一文件可有多个 Target。
- 同一位置（`file` + locator）只能登记一次，否则 `E_CONFIG`/`E_DUPLICATE`。
- 事实值不能包含换行或控制字符；重复 key（严格 JSON 与 JSON5 都一样）→ `E_CONFIG`。
- 值形似密钥（`AKIA`、`ghp_`、`gho_`、`sk-` 前缀，或包含
  `-----BEGIN ` 与 `PRIVATE KEY-----`）会被拒绝（`E_CONFIG`）。
- `format` 与字段不匹配（如 json 目标带 `pattern`、marker 目标带 `path`）→ `E_CONFIG`。

### 4.4 定位器与编码选择

每个 Target 只用一种定位方式（**路径 > inline > marker > pattern**，由 `format` 决定；文本文件默认推荐 inline，marker 兼容保留）：

| format | 定位方式 | 写入编码默认值 |
|---|---|---|
| `json` / `json5` | 结构路径 | `json`（保留原 token 的引号风格） |
| `inline` | 内联事实标记 `{facts.<key>:<value>}` | `raw` |
| `marker` | 注释标记（兼容） | `raw` |
| `pattern` | 单星通配符 | `raw` |

`encode` 可显式覆盖（例如 `encode: "raw"` 表示写裸值）。

### 4.5 规范形与注释

所有维护命令共用同一 writer：读入 → 修改内存 → 校验 → 原子写回。规范形为：

- `facts` 按 key 升序；
- `targets` 按 `(file, fact, locator)` 升序，locator = `path` / `inline:<key>` / `marker:<name>` / `pattern:<template>`；
- 2 空格缩进、LF、文件结尾一个换行；
- 输出是合法 JSON，同时也是合法 JSON5（不含注释）。

**注释保留**：`check` / `sync` / `get` / `list` 不会改配置；
`set` / `unset` / `attach` / `detach` 会按规范形重写（排序、缩进统一），但会保留：

- 文件头注释（顶层对象之前）；
- facts / targets 条目正上方的连续注释行；
- 条目行尾注释；
- 文件末尾注释。

无法归属到具体条目的游离注释（例如顶层成员之间的注释）不保证保留。长期说明建议写入
文件头或对应事实/目标上方。

无实质变化时不写盘（`changed: false`），保证维护命令幂等。

---

## 5. 命令参考

全局约定：

- 命令名：`check` `sync` `get` `list` `set` `unset` `attach` `detach` `describe`（共 9 个）。
- 全局选项：`--config <file>` 指定标准事实文件（§4.1）；`--help` / `-h` 查看完整用法；
  `--version` / `-V` 输出版本号。帮助与版本选项优先于命令解析。
- `--json`：单行紧凑 JSON 输出。
- 未知命令/参数错误 → `E_ARGS`，退出 2。
- 所有错误输出到 stderr：`error  <CODE>  <message>`。

### 5.1 `check` — 检查一致性

```
facts check [--json] [--paths <p>...] [--fact <k>...] [--hook]
```

| 选项 | 说明 |
|---|---|
| `--json` | JSON 输出 |
| `--paths <p>...` | 只检查这些文件路径前缀（`/` 归一化），可多次给 |
| `--fact <k>...` | 只检查这些事实 key，可多次给 |
| `--hook` | 输出单行决策 JSON（一致时为空；退出码不变） |

- 只读，不修改任何文件。
- 退出码：全部一致 0；有 `drift` 1；有 `blocked` 2。

文本输出（有漂移时）：

```
drift    package.json#version  "1.9.0" → "2.4.0"
blocked  README.md#app.version  missing: 未找到标记
2 slots: 1 drift, 1 blocked
```

全部一致时只输出一行 `all consistent`。

### 5.2 `sync` — 安全修复漂移

```
facts sync [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
```

| 选项 | 说明 |
|---|---|
| `--dry-run` | 只报告将改什么，不写盘 |
| `--require-clean` | 受管区间自 `HEAD` 后被手改则 `blocked: tampered`，拒绝写入 |

- 先解析全部 Target；只要存在任何 `blocked`，**整体不写任何文件**，退出 2。
- 只替换目标值的字节区间；多 Slot 按文件聚合、按偏移倒序替换。
- 同目录临时文件 → `fsync` → `rename` 原子覆盖，保留原权限位。
- 写入前重算文件哈希；若检查后文件又被修改，放弃写入并报 `E_IO`。
- 幂等：`sync` 后再 `sync` 写入 0 字节。
- **写入成功后自动复核**：sync 会对修复后的结果再跑一次判定，确认受管位置已全部一致；
  复核失败会以 `E_IO` 退出 2，不会输出“看似成功”的结果。因此正常修复后不需要再手动 `facts check`。
- 退出码取**写入前**的状态：本次修复了 drift → 1；干净 → 0；有 blocked → 2。
  因此 `check; sync` 典型流程是 1 → 1（已修复），随后 `check` 为 0。

### 5.3 `get` — 查看一个事实及其文件状态

```
facts get <key> [--json]
```

只读；列出该事实的每个 Target 值、状态与汇总。即使存在 drift/blocked 也退出 0；
事实 key 不存在 → `E_NOT_FOUND`（退出 2）。

```
app.version = "2.4.0"
  package.json  json    "1.9.0"   drift
  README.md     inline  2.4.0     ok
2 files: 1 ok, 1 drift
```

### 5.4 `list` — 列出事实或受管文件

```
facts list [--files] [--json]
```

```
$ facts list
app.version      "2.4.0"  2 files
build.retries    3        1 file

$ facts list --files
README.md     inline:app.version
package.json  json    version
```

只读。`--files` 时列出每个 Target：文件、格式、locator。

### 5.5 `set` — 新增或更新事实

```
facts set <key>=<value> [--type string|number|boolean] [--dry-run] [--json]
```

- upsert；`--type` 缺省 `string`。
- `number` 必须是合法 JSON 数字；`boolean` 必须是 `true` / `false`。
- 同值不写盘（`changed: false`），幂等。
- `--dry-run` 打印即将产生的配置 diff，不写盘。

```sh
facts set app.version=2.5.0
facts set build.retries=3 --type number
facts set feature.newHome=true --type boolean
```

### 5.6 `unset` — 删除事实

```
facts unset <key> [--cascade] [--dry-run] [--json]
```

- 不存在 → noop，退出 0。
- 仍被 Target 引用 → `E_IN_USE`（退出 2）；`--cascade` 连同引用它的 Target 一起删除。
- 只改事实文件，绝不改目标文件。

### 5.7 `attach` — 登记文件定位关系

```
facts attach <file> --fact <key> [--format json|json5|inline|marker|pattern|auto]
              [--path <p>] [--pattern <t>] [--marker <name>]
              [--replace] [--append] [--sync] [--dry-run] [--json]
```

| 选项 | 说明 |
|---|---|
| `--fact` | 必需；事实必须存在，否则 `E_NOT_FOUND` |
| `--format` | 默认 `auto`：`.json`→json；`.json5`/`.jsonc`→json5；文本/代码扩展名→inline；否则须给 `--format pattern` 或 `--pattern`，否则 `E_FORMAT` |
| `--path` | json/json5 必需 |
| `--pattern` | pattern 必需 |
| `--marker` | marker 可选，默认等于 fact key |
| `--replace` | 同文件同 locator 已登记时覆盖；否则 `E_DUPLICATE` |
| `--append` | marker/inline：定位不到时在文件末尾补一行标记并写入当前事实值；inline 追加行会按文件注释语法包裹（如 `<!-- {facts.app.version:2.4.0} -->`） |
| `--sync` | 登记后立即修复本次登记的 Slot |
| `--dry-run` | 只打印配置 diff，不写事实文件、不改目标文件 |

默认只登记、只预检（只读），输出该 Slot 状态；定位不到时输出 `hint`，退出 0。

```sh
facts attach package.json --fact app.version --path version
facts attach README.md --fact app.version --append          # 默认 inline，追加注释包裹的内联标记
facts attach .env --fact app.version --format pattern --pattern 'APP_VERSION=*'
facts attach AppScope/app.json5 --fact app.version --path app.versionName --sync
```

`--append` 默认追加 inline 标记，并按文件类型用注释包裹（避免破坏渲染/语法）：

```
<!-- {facts.app.version:2.4.0} -->      # .md/.html/... 文件
// {facts.app.version:2.4.0}            # .js/.ts/.go/... 文件
# {facts.app.version:2.4.0}             # .py/.sh/.yaml/... 文件
```

显式 `--format marker` 时追加旧注释标记（`<!--[app.version]-->2.4.0<!--[/app.version]-->` 等）。
目标文件必须已存在；不以换行结尾时先补 `\n` 再追加。
追加/立即同步后若仍未恢复为 `ok`，命令以非 0 退出；事实值包含 inline 结束符 `}` 或
marker 闭合符时会在配置校验阶段被拒绝，避免生成坏标记。

### 5.8 `detach` — 移除登记

```
facts detach <file> [--fact <key>] [--dry-run] [--json]
```

- 只删除事实文件中的登记，**绝不修改目标文件**（取消维护 ≠ 回滚内容）。
- 不存在 → noop，退出 0。
- 给 `--fact` 时只删除该文件上该事实的登记。

### 5.9 `describe` — 输出能力与约束

```
facts describe [--json]
```

无需事实文件，可在任何目录运行。JSON 输出（Agent 启动时一次性获取能力）：

```json
{"schema":1,"tool":"facts","version":"0.0.8.a",
 "commands":[
  {"name":"check","writes":false},{"name":"sync","writes":true},
  {"name":"get","writes":false},{"name":"list","writes":false},
  {"name":"set","writes":true},{"name":"unset","writes":true},
  {"name":"attach","writes":true},{"name":"detach","writes":true},
  {"name":"describe","writes":false}],
 "states":["ok","drift","blocked"],
 "blockedCodes":["missing","ambiguous","tampered","protected","encoding","too_large"],
 "errorCodes":["E_CONFIG","E_ARGS","E_NOT_FOUND","E_DUPLICATE","E_IN_USE","E_FORMAT","E_ENV","E_IO"],
 "formats":["json","json5","marker","pattern","inline"],
 "config":{"flag":"--config","default":"facts.json5","candidates":["facts.json5","facts.json"]},
 "limits":{"maxFileBytes":2097152,"maxPatternChars":256}}
```

---

## 6. 定位器

当前有四种定位器。**文本文件中默认推荐 inline**（`{facts.<key>:<value>}`，自带 fact key、
可读且可直接写入正文）；需要隐藏在注释中或兼容旧仓库时显式使用 marker。

一个 Target 只用一种定位方式。定位只返回字节区间，**不重建文档、不重新序列化**。
定位结果必须唯一：0 处 → `missing`；多处命中或结构歧义 → `ambiguous`；不做模糊匹配。

### 6.1 结构路径（`json` / `json5`）

```
path     = segment { "." segment }
segment  = key [ selector ]
selector = "[" ( name | "#" index | key "=" value ) "]"
```

| 写法 | 语义 |
|---|---|
| `a.b.c` | 逐层进入对象 |
| `arr[api_base]` | 裸名选择器：匹配元素的 `name` 字段；元素是字符串时匹配其值 |
| `arr[api_base].value` | 匹配元素后取字段 |
| `arr[k=v]` | 显式字段匹配 |
| `arr[#2]` | 下标（从 0 开始） |

规则与错误：

- 穿过数组必须给选择器，否则 `E_CONFIG`；
- 裸名匹配到对象元素但没有 `name` 字段 → `E_CONFIG`；
- 命中 0 处 → `blocked: missing`；
- 目标路径上出现重复 key → `blocked: ambiguous`；显式下标越界/选择器命中多处同样 `ambiguous`；
- 扫描器只定位：跳过 `//` 与 `/* */` 注释，支持无引号 key、单引号、尾逗号、跨行值、BOM；
  字符串内的 `\"`、`\uXXXX` 不会误判边界。

### 6.2 注释标记（`marker`，兼容保留）

语法固定：`[名字]值[/名字]`，整体位于该文件类型的注释内。
0.0.8.a 起文本文件默认推断 inline；marker 需显式 `--format marker`，用于必须隐藏标记或兼容旧配置的场景。

| 扩展名 / 文件名 | 注释符 | 示例 |
|---|---|---|
| `.md` `.html` `.htm` `.xml` `.svg` `.vue` | `<!-- -->` | `<!--[app.version]-->2.4.0<!--[/app.version]-->` |
| `.js` `.ts` `.ets` `.jsx` `.java` `.kt` `.rs` `.go` `.c` `.cpp` `.cs` `.swift` `.php` | `//` | `// [app.version]2.4.0[/app.version]` |
| `.py` `.rb` `.sh` `.yaml` `.yml` `.toml` `.ini` `.conf` `.properties` `.mk` `Dockerfile` `Makefile` | `#` | `# [app.version]2.4.0[/app.version]` |

- 名字默认等于 fact，可由 `targets[].marker` 覆盖。
- **行注释标记（`//` / `#`）必须是独立注释行**：注释前缀前只能有空白，不能把标记拼在代码后面。
  这样代码字符串里的伪标记不会被误判（HTML 风格标记支持行内写法，如 README 示例）。
- 值不跨行；只替换值，注释符与方括号原样保留。
- 同一名字可出现多对标记，共用同一 Slot，全部必须相等（否则 drift，`sync` 全部修正）。
- 0 对 → `missing`；不成对/嵌套 → `ambiguous`；扩展名不在表内 → `E_FORMAT`。
- 值两侧空白：比较前 trim，写回时保留原有前后空白。

Markdown 渲染后标记不可见，这是用注释包裹的原因。

### 6.3 通配符（`pattern`）

模板中**恰好一个** `*`，其余为字面量；用于无结构、无法挂注释的纯文本。

| 模板 | 命中 | 捕获 |
|---|---|---|
| `APP_VERSION=*` | `APP_VERSION=1.9.0` | `1.9.0` |
| `version = "*"` | `version = "2.4.0"` | `2.4.0` |
| `Copyright (c) *` | `Copyright (c) 2020-2026` | `2020-2026` |

- 先定位字面量前缀首次出现处，向后最短匹配到下一段字面量；`*` 在末尾时匹配到行尾（不含换行）。
- 0 处 → `missing`；多于 1 处 → `ambiguous`。
- 模板中 `*` 数量不为 1、长度 > 256 字符、文件 > 1 MiB → `E_CONFIG`。
- 报告恒带 `lossy: true`（该定位方式可能匹配到非预期内容，需人工确认一次）。

---

### 6.4 内联事实标记（`inline`）

语法：

```
{facts.<fact-key>:<value>}
```

示例：

```md
版本 {facts.app.version:2.4.0}
主色 {facts.color.mainColor:#007AFF}
```

内联标记自带事实 key，可在任意文本文件（Markdown、代码、配置）中使用，不要求位于注释；
定位器只替换冒号后、`}` 前的值区间，其余字节原样保留。

规则：

- 同一 fact 可出现多次，共用同一个 Slot，全部必须一致；`sync` 会一次修正全部。
- 值两侧空白先 `TrimSpace` 再比较，写回时保留原有空白。
- `value` 不能包含 `}` 或换行；事实值若包含 `}` → `E_CONFIG`（该事实不能登记 inline 目标）。
- inline 只支持 `encode: raw`（直接写裸值）；数字/布尔按 raw 字面量写回。
- 只识别 `{facts.<该 Target 的 fact key>:…}`；其它 fact 的标记忽略。
  出现 `{facts.<key>:` 但缺少 `}` → `blocked: ambiguous`（fail closed）。
- 登记：`facts attach NOTICE.md --fact app.version --format inline`；
  `--append` 仍只适用于 marker，inline 标记由人或工具直接写入。
- locator 显示为 `inline:<fact-key>`。

设计参考：华为 HarmonyOS 的 `element` 资源采用“按类型分文件 + name/value 表 + `$r('app.type.name')`
命名引用”的思路；inline 标记把“命名引用”和当前值一起写进文本，使 factcli 无需运行时可解析环境
即可直接做字节级一致性检查与替换（见本手册 §1 的边界说明）。

## 7. 判定、退出码与保护清单

### 7.1 三种状态

| 状态 | 含义 | 退出码 |
|---|---|---|
| `ok` | 解码后的文件值 == 事实值 | 0 |
| `drift` | 不相等，且可安全重写 | 1 |
| `blocked` | 无法安全处理，必须交人 | 2 |

优先级：存在 `blocked` → 2；否则存在 `drift` → 1；否则 0。

### 7.2 `blocked.code`

| code | 触发 |
|---|---|
| `missing` | 定位不到（路径不存在 / 无标记 / 通配无命中 / 文件不存在） |
| `ambiguous` | 命中多处、重复 key、标记不成对或嵌套、JSON5 结构无法解析 |
| `tampered` | `--require-clean` 下受管区间自 `HEAD` 后被改 |
| `protected` | 锁文件、生成物、依赖目录、二进制、符号链接逃逸 |
| `encoding` | 非 UTF-8 |
| `too_large` | 文件超过 2 MiB |

### 7.3 比较规则

- 字符串：逐字节相等，不 trim（marker / inline 的值先 `TrimSpace` 再比）。
- 数字：按数值比较（`1000000` 与 `1_000_000` 相等；支持 `1e3`、十六进制等 JSON5 写法）。
- 布尔：严格相等。

### 7.4 保护清单

以下情况报 `blocked: protected` 或对应 code，**不静默跳过**：

| 类别 | 规则 |
|---|---|
| 锁文件 | `package-lock.json` `pnpm-lock.yaml` `yarn.lock` `poetry.lock` `Pipfile.lock` `uv.lock` `Cargo.lock` `go.sum` `composer.lock` `Gemfile.lock` |
| 生成物 | 前 5 行含 `@generated` / `DO NOT EDIT` / `Code generated by` / `此文件由` |
| 依赖目录 | 路径含 `node_modules/` `vendor/` `.venv/` `Pods/` `third_party/` |
| 版本库元数据 | 路径含 `.git/` `.hg/` `.svn/`（避免改写 Git 配置/hook） |
| 二进制 | 前 8 KiB 含 NUL |
| 超大 | 超过 2 MiB（`too_large`） |
| 越界 | 词法上越出仓库根 → `E_CONFIG`；符号链接逃逸 → `protected` |
| 编码 | 非 UTF-8（`encoding`） |

### 7.5 错误码（配置/命令/环境错误）

| code | 触发 | 退出码 |
|---|---|---|
| `E_CONFIG` | 事实文件不合法：schema、version、路径文法、JSON5 语法、通配符非法、重复登记、目标越界、配置不存在 | 2 |
| `E_ARGS` | 参数缺失或互斥（如 json 未给 `--path`）、未知命令/选项 | 2 |
| `E_NOT_FOUND` | `attach`/`get` 引用的事实不存在 | 2 |
| `E_DUPLICATE` | `attach` 同文件同定位重复登记且未给 `--replace` | 2 |
| `E_IN_USE` | `unset` 的事实仍被引用且未给 `--cascade` | 2 |
| `E_FORMAT` | 无法推断格式，或 inline append 不适用于 JSON 文件 | 2 |
| `E_ENV` | `--require-clean` 但不在 git 仓库 | 2 |
| `E_IO` | 读写失败、检查后文件被并发修改 | 2 |

---

## 8. 输出契约（文本 / JSON / Hook）

### 8.1 JSON 基础信封

所有 `--json` 输出都是**单行紧凑 JSON**，首字段为 `schema`（当前 `1`），包含
`tool: "facts"` 与注入版本 `version`。

`check` / `sync`：

```json
{"schema":1,"tool":"facts","version":"0.0.8.a","command":"check","ok":false,
 "summary":{"ok":1,"drift":2,"blocked":1},
 "slots":[
  {"id":"package.json#version","state":"drift","fact":"app.version","file":"package.json",
   "format":"json","locator":"version","lossy":false,"from":"\"1.9.0\"","to":"\"2.4.0\"","next":"facts sync"},
  {"id":"docs/conf.py#pattern","state":"blocked","code":"ambiguous","hint":"命中 2 处","next":null}]}
```

`sync` 额外输出三个阶段（`summary` 保留为写入前统计以兼容旧消费方）：

```json
{"schema":1,"tool":"facts","version":"<version>","command":"sync","ok":true,
 "summary":{"ok":2,"drift":1,"blocked":0},
 "before":{"ok":2,"drift":1,"blocked":0},
 "written":{"files":1,"slots":1},
 "after":{"ok":3,"drift":0,"blocked":0},
 "slots":[...]}
```

- `before`：写入前统计；`written`：实际写入的文件/Slot 数；`after`：写入后复核统计。
- `ok` 表示**命令是否成功完成**：无 blocked；写入后复核通过；`--dry-run` 允许保留 drift。
- 退出码仍按写入前状态（drift 有过写入 → 1），与 JSON `ok` 含义不同，文档与 Agent 需分别处理。
- `slots` 只含非 `ok` 项；排序按文件、locator 的码点顺序。
- `from` / `to` 是原始 token（含引号），不是解码后的值。
- drift 项带 `next: "facts sync"`；blocked 项 `next: null`，并带 `code` 与 `hint`。
- `ok` 为 `true` 当且仅当没有 drift 且没有 blocked。

### 8.2 维护命令信封

```json
{"schema":1,"tool":"facts","version":"0.0.8.a","command":"attach","ok":true,
 "changed":true,"slot":{"id":"README.md#app.version","fact":"app.version","state":"ok"}}
```

- `changed`：事实文件是否实际被改写；`--dry-run` 下恒为 `false` 并带 `diff`。
- `set` / `unset` 带 `key`、`value`、`removed`；`detach` 带 `removed`；`--dry-run` 带 `diff`（行级 diff 文本）。

### 8.3 `--hook` 决策

`check --hook`：一致时 stdout 为空；否则单行：

```json
{"schema":1,"decision":"block","code":"drift","reason":"3 slots drifted","fix":"facts sync"}
```

- blocked 时 `code` 取具体 blocked code（如 `missing`），`fix` 为 `null`。
- 退出码不变（drift 1 / blocked 2），宿主据此决定是否拦截。

### 8.4 文本输出

- `check`：`<state>  <file>#<locator>  <详情>`，末行汇总；全 `ok` 时只输出 `all consistent`。
- 排序稳定，无时间戳、无颜色、无 locale 依赖，可逐字比较。

---

## 9. 维护工作流

### 9.1 先登记、再对齐

```sh
# 1) 登记（只读预检，不改目标文件）
facts attach AppScope/app.json5 --fact app.version --path app.versionName
# attached AppScope/app.json5#app.versionName  drift

# 2) 修复本次登记
facts attach README.md --fact app.version --append --sync
```

### 9.2 文档纳管（--append）

```sh
facts attach CHANGELOG.md --fact app.version --append
```

定位不到标记时，在文件末尾追加一行 `<!-- {facts.app.version:2.4.0} -->`（inline，注释包裹）；
已存在标记时不做任何文件修改。

### 9.3 只取消维护，不恢复内容

```sh
facts detach legacy/old.md
detached 1 target
```

目标文件内容保持不变。

### 9.4 删除事实

```sh
$ facts unset app.apiBase
error  E_IN_USE  事实 "app.apiBase" 仍被 1 个目标引用，使用 --cascade 一并删除

$ facts unset app.apiBase --cascade
unset app.apiBase
```

### 9.5 预演

```sh
facts set app.version=2.5.0 --dry-run
# --- facts.json5
# +++ facts.json5
# -     "app.version": "2.4.0",
# +     "app.version": "2.5.0",

facts sync --dry-run        # 报告将修复的 slots，不写目标文件
facts attach README.md --fact app.version --append --dry-run   # 只打印配置 diff
```

---

## 10. Git 保护：--require-clean

默认 `sync` 直接重写漂移位置。加 `--require-clean` 后，写入前用 Git 作基线：

| 当前文件值 vs `git show HEAD:<file>` | 判定 |
|---|---|
| 相等（提交后没人动过这个位置） | `drift`，可写 |
| 不等（有人改过） | `blocked: tampered`，拒绝写入 |
| 文件未被跟踪 / 不在 HEAD 中 | 视为干净 |

- 非 git 仓库 → `E_ENV`（退出 2）。
- 基线中定位不到受管位置、或标记数量变化 → 保守判定 `tampered`。
- 不需要锁文件：Git 已经是更准确的基线记录。

```sh
facts sync --require-clean
# 若有人手改过受管值：
# blocked  package.json#version  tampered: 受管区间自 HEAD 后已被修改
```

---

## 11. Agent 与 GAF / Hook 集成

Agent 工作流：

```
1. facts describe --json              # 一次性获取命令、状态、错误码、限制、配置发现能力
2. facts check --paths <edited...> --json
3. exit 1 → facts sync --paths <edited...>
   exit 2 → 停止，把 slots[].hint 报告给人
4. facts check --hook                 # 收尾/提交前闸门
```

Hook 挂载建议：

| 事件 | 建议命令 | 退出码处理 |
|---|---|---|
| 编辑后 | `facts check --paths <file> --hook` | 1/2 仅提示，不阻断 |
| 提交前 | `facts check --hook` | 1/2 阻断 |
| CI | `facts check --json` | 1/2 失败 |
| Agent 结束前 | `facts check --hook` | 1/2 阻断 |

拦截点应放在能阻止后果的位置：编辑后阻断没有意义（文件已落盘），提交前与收尾才是闸门。

factcli 与 GAF 的关系：**GAF 决定应该做什么，Agent 决定如何理解和执行，factcli 保证约定的事实在
文件中保持一致。** factcli 不修改 GAF 的 Node 状态，不负责 SPEC / Scope / 权限；只有 CLI，无 SDK / MCP。

---

## 12. 安全模型

| 威胁 | 缓解 |
|---|---|
| 配置指向仓库外 | 相对路径校验 + 符号链接逐组件解析，逃逸报 `blocked: protected` |
| 值注入换行破坏文件 | 事实值禁止换行；JSON 编码统一转义 |
| 密钥进仓库 | 值形似密钥直接拒绝 |
| 超大 / 二进制拖慢 | 2 MiB 上限 + NUL 嗅探 + UTF-8 校验 |
| 覆盖人工修改 | `--require-clean` 基于 Git 基线；`tampered` 阻断 |
| 多文件部分写入 | `sync` 两阶段提交：全部临时文件就绪后统一 rename；失败回滚已替换文件 |
| 维护命令并发 | 事实文件进程级排他锁；锁文件位于临时目录 |
| 改写版本库元数据 | `.git/` `.hg/` `.svn/` 在保护清单中 |
| 并发写同一文件 | 同目录临时文件 + `fsync` + `rename` 原子替换 |
| TOCTOU | 写入前重算 sha256，与检查时不一致则 `E_IO` |
| 写到锁文件/生成物 | 保护清单阻断，不静默跳过 |

---

## 13. 性能

开发机基准（Apple M2，`go test -bench`，50 个 JSON 文件 / 500 个 Slot）：

| 基准 | 结果 |
|---|---|
| `BenchmarkCheck`（50 文件 / 500 Slot） | ≈ 1.58 ms/op，351 KB/op，3.6k allocs/op |
| `BenchmarkConfigLoad`（500 Target 配置） | ≈ 0.76 ms/op，580 KB/op，6.1k allocs/op（含重复 key 检查） |
| JSON 路径定位（1 MiB 文件） | ≈ 0.95 ms，2 次分配 |
| marker 定位（8 KiB 文本） | ≈ 277 ns |
| pattern 最坏情况（1 MiB、大量前缀无 suffix） | ≈ 15 µs，O(n) 线性 |
| CLI `facts check --json`（含进程启动） | ≈ 6.5 ms（中位数 20 次） |
| CLI `facts describe --json` | ≈ 3.9 ms |

设计目标（DESIGN §16.3）：冷启动 ≤ 10 ms、50 文件 / 500 槽位全量 check ≤ 150 ms，均已满足。

复现：

```sh
go test -run '^$' -bench . -benchmem ./internal/check
make race fuzz        # 竞态检测 + 模糊测试
```

实现要点（也是性能来源）：

- 定位只扫字节区间，不建 AST、不重新序列化；
- 单次 JSON5 引擎（`internal/json5`）同时服务定位器与配置解析；
- 严格 JSON 配置跳过 JSON5 归一化（`json.Valid` 快路径）；
- 每个文件只打开一次，符号链接目录解析结果按目录缓存；
- 只有 drift 文件在需要时计算 sha256；
- 零第三方依赖，单静态二进制；
- `check` 逐文件处理并及时释放文件内容，空间上界为 O(最大单文件 + Slot 数)；
- 完整依赖方向、文件布局与复杂度表见 [`ARCHITECTURE.md`](ARCHITECTURE.md)。

---

## 14. 常见问题

**Q：`facts` 和仓库名 `factcli` 是什么关系？**
仓库叫 `factcli`，二进制与命令名是 `facts`。文档中两者混用时，`facts ...` 指命令行调用。

**Q：为什么默认文件名是 `facts.json5`？我已有 `facts.json` 怎么办？**
两者都支持：发现顺序为 `facts.json5` → `facts.json`。旧文件可直接继续用；
想升级为 JSON5 只需改名并在里面加注释（规范形输出本身是合法 JSON），
或直接用 `--config facts.json` 显式指定。

**Q：注释会保留吗？**
读取完全支持注释与 JSON5 语法。`set` / `unset` / `attach` / `detach` 重写事实文件时
**保留文件头、条目上方与行尾注释**（按规范形重新排序）；无法归属的游离注释不保证保留。
`check` / `sync` / `get` / `list` 从不改写事实文件。

**Q：`check` 退出 2 怎么办？**
看 `slots` 里的 `blocked.code` 与 `hint`。`missing`/`ambiguous` 通常是路径或标记写错；
`tampered` 说明有人手改过受管值（用 `--require-clean` 时）；`protected` 表示文件在保护清单内；
`encoding`/`too_large` 表示文件本身不适合纳入。修正配置或文件后再重试，不要绕过。

**Q：为什么 `sync` 有 drift 也退出 1？**
退出码取写入前的状态，便于脚本判断“本次是否修复了东西”。修复后再次 `check` 应为 0。

**Q：可以管理多个独立事实文件吗？**
可以，但一次调用只用一个。用 `--config` 指定，仓库根与 Target 相对路径随之变化（相对于该文件目录）。

**Q：支持 Windows 吗？**
本轮发布仅 macOS / Linux（arm64 / amd64）。设计文档明确 Windows 不在范围。

**Q：锁文件/生成文件为什么不能管？**
它们由工具生成，回改会被下次生成覆盖，且破坏校验语义。factcli 会明确报 `blocked`，不静默跳过。

**Q：`attach --append` 会不会创建目标文件？**
不会。文件必须已存在，否则报错。

**Q：如何做 CI 校验？**
在 CI 中运行 `facts check --json`；退出码 1/2 即失败。需要修复时人工执行 `facts sync` 并提交。

---

## 15. 版本策略

版本号形如 `0.0.x.a`（当前 `0.0.8.a`）。发布后**只允许修改 `x` 位的数字**：
每次只增大 x 位（例如 `0.0.1.a` → `0.0.2.a`），a 位保持不变。

`facts describe --json` 的 `version` 与 `-ldflags -X main.version` 注入值一致；
发布 tag 与二进制注入版本相同。

**版本号权威事实**是本仓库根目录 `facts.json5` 的 `project.version`；
`facts sync` 会把它写入 `internal/version/version.go` 与文档中的受管位置，
`Makefile`、测试、CI 与 release 工作流再从 `internal/version/version.go` 或 tag 派生。
升级 `x` 时：

1. 修改根目录 `facts.json5` 的 `project.version`；
2. 运行 `make facts-sync`（构建并执行 `facts sync`）；
3. `make vet test cross verify`；
4. 提交后打 `v<version>` tag 并推送；release 工作流会校验 tag 与版本源一致。

注意 `-ldflags -X main.version` 仍可覆盖二进制内嵌版本（发布流程就是这样注入 tag 版本）。

然后：`make vet test cross verify` → 提交 → 打 `v<version>` tag 并推送 → release 工作流构建并上传四平台产物。

---

完整设计背景见 [`DESIGN.md`](DESIGN.md)、实现依据见 [`TASK.md`](TASK.md)，
已知偏差与取舍见 [`../TODO.md`](../TODO.md)；工程流程见
[`../CONTRIBUTING.md`](../CONTRIBUTING.md)、变更历史见 [`../CHANGELOG.md`](../CHANGELOG.md)、
安全策略见 [`../SECURITY.md`](../SECURITY.md)。
