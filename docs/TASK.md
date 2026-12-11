> 注意：0.0.9.a 已移除 marker 定位器；当前实现以 [USER_GUIDE.md](USER_GUIDE.md) 为准，本文中 marker 相关内容仅作历史记录。

# facts — 实现任务书

> 本文是**唯一的实现依据**。只写规则，不写理由。凡本文未规定者，不得自行发明：记入 `TODO.md` 并停下。
> 语言 Go 1.22+，仅标准库，`go.mod` 不得出现 `require`。

---

## 1. 交付物

```
facts/
  go.mod                    module facts；go 1.22
  cmd/facts/main.go         入口：装配、退出码
  internal/
    cli/                    命令与标志
    config/                 facts.json 读写与校验
    model/                  Fact / Target / Slot / State
    locate/                 json.go · marker.go · pattern.go
    write/                  splice + 原子替换
    report/                 text / json 渲染
    vcs/                    --require-clean（git）
    errs/                   错误码
  testdata/                 黄金用例
  TODO.md                   未覆盖问题记录
```

依赖方向：`cli → locate|write|report → model`。`model` 不依赖任何内部包。

---

## 2. 配置文件 `facts.json`

仓库根，UTF-8 无 BOM，LF，2 空格缩进。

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
| `facts` | 是 | key 匹配 `^[a-z0-9]+(\.[a-z0-9]+)*$`；值只能是 string / number / bool；不得含换行 |
| `targets[].fact` | 是 | 必须存在于 `facts` |
| `targets[].file` | 是 | 相对路径，`/` 分隔；解析后必须位于仓库根内 |
| `targets[].format` | 是 | `json` / `json5` / `marker` / `pattern` |
| `targets[].path` | format=json/json5 必需 | 见 §4.1 |
| `targets[].marker` | 否 | 默认等于 `fact` |
| `targets[].pattern` | format=pattern 必需 | 见 §4.3 |
| `targets[].encode` | 否 | `json` / `raw`；默认 json/json5→`json`，marker/pattern→`raw` |

校验失败一律 `E_CONFIG`（退出 2），不执行任何写入。

值形如密钥时拒绝：前缀 `AKIA`、`ghp_`、`gho_`、`sk-`，或包含 `-----BEGIN ` 且含 `PRIVATE KEY-----`。

**规范形**（所有维护命令写回时必须满足）：`facts` 按 key 升序；`targets` 按 `(file, fact, locator)` 升序，locator = `path` 或 `marker:<name>` 或 `pattern:<tmpl>`；文件结尾一个换行。

---

## 3. 判定

每个 Slot 得到且只得到一种状态：

| 状态 | 条件 |
|---|---|
| `ok` | 解码后的文件值 == 事实值 |
| `drift` | 不相等，且可安全重写 |
| `blocked` | 无法安全处理，必带 `code` |

`blocked.code` 取值：

| code | 触发 |
|---|---|
| `missing` | 定位不到（路径不存在 / 无标记 / 通配无命中） |
| `ambiguous` | 命中多于一处 / 重复 key / 标记不成对或嵌套 |
| `tampered` | `--require-clean` 且受管区间自 HEAD 后被改 |
| `protected` | 文件属保护清单（§7） |
| `encoding` | 非 UTF-8 |
| `too_large` | 文件超过 2 MiB |

**退出码优先级**：存在 `blocked` → 2；否则存在 `drift` → 1；否则 0。

**比较规则**：

- 字符串：逐字节相等，不 trim（marker 的值先 TrimSpace 再比）。
- 数字：按数值比较（`1000000` 与 `1_000_000` 相等）。
- 布尔：严格相等。

---

## 4. 定位器

一个 Target 只用一种。优先级：路径 > 标记 > 通配符。

### 4.1 路径（json / json5）

```
path     = segment { "." segment }
segment  = key [ selector ]
selector = "[" ( name | "#" index | key "=" value ) "]"
```

| 写法 | 语义 |
|---|---|
| `a.b.c` | 逐层进入对象 |
| `arr[api_base]` | 匹配元素 `name` 字段 == `api_base`；元素是字符串时匹配其值 |
| `arr[api_base].value` | 匹配后取字段 |
| `arr[k=v]` | 显式字段匹配 |
| `arr[#2]` | 下标，`#` 前缀 |

错误：穿过数组未给选择器 → `E_CONFIG`；裸名匹配但元素无 `name` → `E_CONFIG`；命中 0 处 → `missing`；命中多处或重复 key → `ambiguous`。

扫描器要求（只定位，不构造 AST）：跳过 `//` 与 `/* */` 注释；支持无引号 key、单引号、尾逗号、跨行值、BOM；字符串内 `\"`、`\uXXXX` 不误判边界。

### 4.2 标记（marker）

语法固定：`[名字]值[/名字]`，整体位于该文件类型的注释内。

| 扩展名 / 文件名 | 注释符 | 示例 |
|---|---|---|
| `.md` `.html` `.htm` `.xml` `.svg` `.vue` | `<!-- -->` | `<!--[app.version]-->2.4.0<!--[/app.version]-->` |
| `.js` `.ts` `.ets` `.jsx` `.java` `.kt` `.rs` `.go` `.c` `.cpp` `.cs` `.swift` `.php` | `//` | `// [app.version]2.4.0[/app.version]` |
| `.py` `.rb` `.sh` `.yaml` `.yml` `.toml` `.ini` `.conf` `.properties` `.mk` `Dockerfile` `Makefile` | `#` | `# [app.version]2.4.0[/app.version]` |

规则：

- 名字默认 = `fact`，可由 `targets[].marker` 覆盖。
- 值不跨行，不得包含 `[/名字]`。
- 同一名字可出现多对，共用同一 Slot，全部必须相等。
- 0 对 → `missing`；不成对 / 嵌套 → `ambiguous`；扩展名不在表内 → `E_FORMAT`。
- 只替换值区间，注释符与方括号原样保留。
- 值两侧空白：比较前 TrimSpace，写入时保留原有前后空白。

### 4.3 通配符（pattern）

模板中**恰好一个** `*`，其余为字面量。

| 模板 | 命中 | 捕获 |
|---|---|---|
| `APP_VERSION=*` | `APP_VERSION=1.9.0` | `1.9.0` |
| `version = "*"` | `version = "2.4.0"` | `2.4.0` |
| `Copyright (c) *` | `Copyright (c) 2020-2026` | `2020-2026` |

- 先定位字面量前缀首次出现处，再向后最短匹配到下一个字面量片段；`*` 在末尾时匹配到行尾（不含换行）。
- 0 处 → `missing`；多于 1 处 → `ambiguous`。
- 模板中 `*` 的数量不是 1 → `E_CONFIG`；模板长度 > 256 → `E_CONFIG`；文件 > 1 MiB → `E_CONFIG`。
- 报告恒带 `lossy: true`。

---

## 5. 写回

1. 先解析全部 Target；**任一 `blocked` 存在时，整体不写任何文件**，退出 2。
2. 每个文件只构造一次新内容：多 Span 按偏移**倒序**替换。
3. 只替换值区间——区间之外的字节（注释、缩进、行尾符、BOM）一律不动。
4. 原子写：同目录临时文件 → 写 → `Sync` → `Rename` 覆盖，保留原文件权限位。
5. `--require-clean` 时，写前用 `git show HEAD:<file>` 取基线；若该区间当前值 != 基线且 != 事实值 → `blocked: tampered`。文件未被 git 跟踪 → 视为干净。
6. 编码为 `json` 时：字符串沿用原 token 引号（`"` 或 `'`）并转义；数字与布尔写字面量。编码为 `raw` 时直接写值，不转义。
7. 幂等：`sync` 后再 `sync` 必须写入 0 字节。

---

## 6. CLI

```
facts check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
facts sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
facts get     <key> [--json]
facts list    [--files] [--json]
facts set     <key>=<value> [--type string|number|boolean]
facts unset   <key> [--cascade]
facts attach  <file> --fact <key> [--format json|json5|marker|pattern|auto] [--path …] [--pattern …] [--marker …] [--replace] [--append] [--sync]
facts detach  <file> [--fact <key>]
facts describe [--json]
```

`--paths`：目标文件路径前缀匹配（`/` 归一化），可多次给。`--fact`：事实 key 精确匹配，可多次给。

### 6.1 文本输出

`check`：

```
drift    package.json#version                  "1.9.0" → "2.4.0"
drift    AppScope/app.json5#app.versionName    '1.9.0' → '2.4.0'
blocked  docs/conf.py#pattern                  ambiguous: 命中 2 处
4 slots: 3 drift, 1 blocked
```

全 `ok` 时输出 `all consistent`（不带 summary 行）。排序：`file` 升序，再 locator 升序，码点比较。

`get <key>`：

```
app.version = "2.4.0"
  package.json            json     "2.4.0"   ok
  AppScope/app.json5      json5    '1.9.0'   drift
  README.md               marker   —         missing
3 files: 1 ok, 1 drift, 1 missing
```

`list`：

```
app.version      "2.4.0"     3 files
```

`list --files`：

```
package.json                     json     version
AppScope/app.json5               json5    app.versionName
README.md                        marker   app.version
```

### 6.2 JSON 输出

`check` / `sync`：

```json
{
  "schema": 1, "tool": "facts", "version": "1.0.0",
  "command": "check", "ok": false,
  "summary": { "ok": 1, "drift": 2, "blocked": 1 },
  "slots": [
    { "id": "package.json#version", "state": "drift", "fact": "app.version",
      "file": "package.json", "format": "json", "locator": "version",
      "lossy": false, "from": "\"1.9.0\"", "to": "\"2.4.0\"", "next": "facts sync" },
    { "id": "docs/conf.py#pattern", "state": "blocked", "code": "ambiguous",
      "hint": "通配符命中 2 处，请收紧模板", "next": null }
  ]
}
```

`slots` 只含非 `ok`。`from`/`to` 是原始 token。

维护命令：

```json
{ "schema": 1, "tool": "facts", "version": "1.0.0", "command": "attach",
  "ok": true, "changed": true,
  "slot": { "id": "README.md#app.version", "fact": "app.version", "state": "drift" } }
```

`changed` 表示配置文件是否被改写，`--dry-run` 下恒 `false`。

`--hook`：`ok` 时 stdout 为空；否则单行

```json
{"schema":1,"decision":"block","code":"drift","reason":"3 slots drifted","fix":"facts sync"}
```

`blocked` 时 `code` 取 `blocked.code`，`fix` 为 `null`。

`describe --json`：

```json
{ "schema":1, "tool":"facts", "version":"1.0.0",
  "commands":[{"name":"check","writes":false},{"name":"sync","writes":true}],
  "states":["ok","drift","blocked"],
  "blockedCodes":["missing","ambiguous","tampered","protected","encoding","too_large"],
  "errorCodes":["E_CONFIG","E_ARGS","E_NOT_FOUND","E_DUPLICATE","E_IN_USE","E_FORMAT","E_ENV","E_IO"],
  "formats":["json","json5","marker","pattern"],
  "limits":{"maxFileBytes":2097152,"maxPatternChars":256} }
```

### 6.3 错误码

| code | 触发 | 退出码 |
|---|---|---|
| `E_CONFIG` | 配置不合法：schema、version、路径文法、通配符含 `*` 数量不为 1 | 2 |
| `E_ARGS` | 参数缺失或互斥（如 json 未给 `--path`） | 2 |
| `E_NOT_FOUND` | `attach` 的 fact 不存在 | 2 |
| `E_DUPLICATE` | 同文件同定位重复登记且未给 `--replace` | 2 |
| `E_IN_USE` | `unset` 的事实仍被引用且未给 `--cascade` | 2 |
| `E_FORMAT` | 扩展名不在注释表内 / 无法推断格式 | 2 |
| `E_ENV` | `--require-clean` 但不在 git 仓库 | 2 |
| `E_IO` | 读写失败 | 2 |

错误输出：stderr 一行 `error  <CODE>  <message>`。

### 6.4 维护命令行为

| 命令 | 行为 |
|---|---|
| `set` | upsert；`--type` 缺省 `string`；`number` 必须能解析为数值，`boolean` 必须是 `true`/`false`；同值不写盘（`changed:false`）；幂等 |
| `unset` | 不存在 → noop 退出 0；被引用 → `E_IN_USE`；`--cascade` 一并删除相关 Target |
| `get` | 只读；列出该 fact 的每个 Target 与当前值；退出 0（配置错误退出 2） |
| `list` | 无 `--files`：每个 fact 一行 + 引用数；有 `--files`：每个 Target 一行 |
| `attach` | 登记并**立即预检**（只读）；`--format auto`：`.json`→json、`.json5`/`.jsonc`→json5、注释表内→marker、否则要求 `--pattern` |
| `attach --append` | 仅 marker；定位不到时在文件末尾补：文件不以换行结尾则先补 `\n`，再按注释符写一行标记与值 |
| `attach --sync` | 登记后立即对该 Slot 执行一次 `sync` |
| `detach` | 只删登记，**绝不改目标文件**；不存在 → noop 退出 0 |

所有维护命令共用同一 writer：读 → 改内存 → 校验 → 按规范形原子写；`--dry-run` 打印将产生的 diff 不写盘。

---

## 7. 保护清单

以下情况报 `blocked: protected`，不得跳过：

| 类别 | 规则 |
|---|---|
| 锁文件 | `package-lock.json` `pnpm-lock.yaml` `yarn.lock` `poetry.lock` `Pipfile.lock` `uv.lock` `Cargo.lock` `go.sum` `composer.lock` `Gemfile.lock` |
| 生成物 | 前 5 行含 `@generated` / `DO NOT EDIT` / `Code generated by` / `此文件由` |
| 依赖目录 | 路径含 `node_modules/` `vendor/` `.venv/` `Pods/` `third_party/` |
| 二进制 | 前 8 KiB 含 NUL |
| 超大 | > 2 MiB |
| 越界 | 解析后不在仓库根内，或经符号链接逃逸 |

---

## 8. 测试与交付标准

### 8.1 testdata 结构

```
testdata/<case>/
  input/            输入仓库快照（含 facts.json）
  cmd               一行命令，如 `check --json`
  want.exit         期望退出码
  want.stdout       期望 stdout（逐字比较；读入时 TrimSpace）
  want/             sync 后期望的文件树（仅 sync 类用例需要）
```

Go 测试遍历目录，逐用例执行，失败时打印 diff。

### 8.2 必须存在的用例

| 用例 | 期望 |
|---|---|
| `check_clean` | 退出 0，stdout `all consistent` |
| `check_drift` | 退出 1，含 `"1.9.0" → "2.4.0"` |
| `check_missing` | 退出 2，`blocked missing` |
| `check_ambiguous_marker` | 退出 2，`blocked ambiguous` |
| `check_protected_lockfile` | 退出 2，`blocked protected` |
| `sync_idempotent` | 第一次退出 1 且改写；第二次退出 0 且文件字节不变 |
| `sync_dry_run` | 退出 1，文件哈希不变 |
| `sync_preserves_format` | 改后除受管值外字节完全一致（注释/单引号/尾逗号/CRLF/BOM） |
| `attach_append` | 文末多一行标记，值正确 |
| `detach_keeps_file` | 配置少一条，目标文件哈希不变 |
| `unset_in_use` | 退出 2，`E_IN_USE` |
| `require_clean_tampered` | 手改后退出 2，`blocked tampered` |

### 8.3 完成定义

1. `go vet ./...` 与 `go test ./...` 全绿。
2. 上表 12 个用例全部存在且通过。
3. `CGO_ENABLED=0` 交叉编译 4 个目标成功：`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`，产物均静态可执行。
4. `facts describe --json` 的 `version` 与 `-ldflags -X main.version` 注入值一致。

### 8.4 禁止事项

- 不新增第三方依赖；不改命令名、标志名、错误码、状态名、JSON 字段名。
- 不发明本文未覆盖的行为：记入 `TODO.md` 并停下。
- 不用 `init()`、反射、全局可变状态、`os.Exit` 以外的控制流技巧。
- 子进程只允许一处：`--require-clean` 调 `git`，直调（不经 shell），参数为常量。
- 不得为通过测试而修改测试或放宽断言。

### 8.5 规模红线

| 项 | 上限 |
|---|---|
| 实现代码（不含测试） | 1200 行；预期 600–900 |
| 命令数 | 9 |
| 配置文件 | 1 个 |
| 第三方依赖 | 0 |
| 常驻进程 / 缓存 / 索引 | 不允许 |
| 定位方式 | 3 种 |

触线即停止开发并回报，不得自行扩容。

---

## 9. 实现顺序

| 阶段 | 内容 | 完成判据 |
|---|---|---|
| P1 | config 解析与规范形写回、json 扫描器、三态判定、`check`/`sync`、原子写 | `check_clean` / `check_drift` / `sync_idempotent` / `sync_preserves_format` 通过 |
| P2 | marker、pattern、保护清单、`--paths`、`--fact`、`--hook`、`--require-clean`、`describe` | 对应 12 用例全部通过 |
| P3 | `set`/`unset`/`get`/`list`/`attach`/`detach` | `attach_append` / `detach_keeps_file` / `unset_in_use` 通过 |
| P4 | 4 平台交叉编译、`describe` 版本注入 | §8.3 全项 |

每阶段结束提交一次，并附 `go test ./...` 输出。
