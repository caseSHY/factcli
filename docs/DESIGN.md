> 注意：0.0.9.a 已移除 marker 定位器；当前实现以 [USER_GUIDE.md](USER_GUIDE.md) 为准，本文中 marker 相关内容仅作历史记录。

# facts — 文件标准内容统一工具 · 设计文档

| 项目 | 内容 |
|---|---|
| 版本 | 2.0（定稿） |
| 日期 | 2026-12-11 |
| 状态 | 可实施 |
| 受众 | 实现者、CI/Hook 接入方、AI Agent 集成方 |
| 实现 | Go 1.22+（仅标准库），目标 Linux / macOS |
| 参考实现 | [`prototype/facts.mjs`](prototype/facts.mjs)（213 行探针，验证了定位与拼接；其配置格式是早期形态，不代表本文 schema） |

---

## 1. 概述

`facts` 保证仓库里同一个值在所有出现的地方逐字节一致。

**输入**是一个文件 `facts.json`：一组命名事实，加一张"哪个文件的哪个位置对应哪个事实"的表。这张表可以手改，也可以由命令维护。

**行为**分两层：`check` 报告哪里不一致、`sync` 就地修好；`get` / `list` 查事实与受管文件的当前内容，`set` / `unset` / `attach` / `detach` 增删改维护关系。

**约束**是三条：

1. **零格式损失** —— 只替换目标值的字节区间，注释、缩进、key 顺序、引号风格、行尾符全部原样保留。
2. **判定可枚举** —— 每个位置只会是 `ok` / `drift` / `blocked` 三种之一，对应退出码 0 / 1 / 2。
3. **只读默认** —— 除 `sync` 外不写盘；`sync` 只在能安全确定目标时写。

它面向人和 AI Agent 共用：输出既可读也可解析，失败必带稳定错误码与可直接执行的下一步。

---

## 2. 问题与边界

### 2.1 最小问题

> 一个值 V 被复制到 N 个位置。V 变化时，副本会漂移。

只有两个动作是刚需：**发现漂移**、**消除漂移**。设计只围绕这两件事，不引入第三件。

### 2.2 为什么需要工具

人记不住 N 个位置；AI Agent 更记不住——它只读它打开的那个文件。文本替换又会误伤注释、CHANGELOG 里的历史版本号、同名但不同义的字符串。

### 2.3 边界

| 在范围内 | 不在范围内 |
|---|---|
| 仓库内的文本文件 | 二进制文档（`.docx` / `.xlsx` / `.pdf` / 图片） |
| 已有值的同步 | 从模板生成整个文件 |
| 单向前进：事实 → 文件 | 双向同步（文件改动反写事实） |
| 精确等值 | 语义分析（如展开 `$r('app.string.x')`） |
| 值级别的最小改动 | 格式化、重排序、美化 |

---

## 3. 设计原则

| 原则 | 含义 |
|---|---|
| 只定位，不解析 | 适配器返回字节区间，不构建文档模型 |
| 显式优于隐式 | 受管位置必须在配置里登记；不扫全仓猜 |
| 歧义即错误 | 定位到 0 处或多处一律失败，不做 best-effort |
| 输出确定 | 排序稳定，无时间戳、无随机、无 locale 依赖 |
| 失败可行动 | 每个失败带 `code`、`hint`、`next` |
| 配置即文档 | 一个文件说清管什么、管哪里 |
| 零依赖 | 只用语言标准库；无网络、无 eval；唯一子进程是 `--require-clean` 调 `git`（直调、无数值参数） |

---

## 4. 概念

| 概念 | 定义 |
|---|---|
| **Fact** | 命名值，如 `app.version = "2.4.0"`。唯一权威。 |
| **Target** | 配置里的一条：某文件的某位置 = 某 Fact。 |
| **Slot** | Target 在文件中解析出的具体位置；ID 为 `file#locator`。判定与报告均以 Slot 为单位。 |
| **Span** | Slot 在文件中的字节区间 `[start, end)`；一个 Slot 可对应多个 Span（同一标记出现多次）。 |
| **State** | `ok` / `drift` / `blocked`。 |

数据流：

```
facts.json ──► Target ──► 适配器 locate() ──► Span[]
                                              │
                        decode(原文) ≟ fact.value
                                              │
                             ┌────────────────┴────────────────┐
                         相等 ok                        不等 drift
                                                              │
                                               encode() → splice → 原子写
```

---

## 5. 配置：`facts.json`

单一文件，放在仓库根。UTF-8、无 BOM、LF、2 空格缩进、对象 key 排序。可以手改，也可以用 §10 的维护命令改，两者产出同一规范形。

```json
{
  "version": 1,
  "facts": {
    "app.apiBase": "https://api.globex.com",
    "app.version": "2.4.0",
    "ui.brandColor": "#007AFF"
  },
  "targets": [
    { "fact": "app.version", "file": "package.json", "format": "json", "path": "version" },
    { "fact": "app.version", "file": "AppScope/app.json5", "format": "json5", "path": "app.versionName" },
    { "fact": "app.apiBase", "file": "entry/src/main/resources/base/element/string.json", "format": "json", "path": "string[api_base].value" },
    { "fact": "app.version", "file": "README.md", "format": "marker" },
    { "fact": "app.version", "file": "docs/conf.py", "format": "pattern", "pattern": "version = \"*\"" }
  ]
}
```

### 5.1 字段

| 字段 | 必需 | 说明 |
|---|---|---|
| `version` | 是 | 规范版本，当前 `1` |
| `facts` | 是 | 扁平映射，key 匹配 `^[a-z0-9]+(\.[a-z0-9]+)*$`；值只能是字符串、数字、布尔 |
| `targets[].fact` | 是 | 引用 `facts` 中的 key，必须存在 |
| `targets[].file` | 是 | 相对仓库根的路径，`/` 分隔 |
| `targets[].format` | 是 | `json` / `json5` / `marker` / `pattern` |
| `targets[].path` | 条件 | `format` 为 json/json5 时必需 |
| `targets[].marker` | 否 | `format` 为 marker 时可选，默认等于 `fact` |
| `targets[].pattern` | 条件 | `format` 为 pattern 时必需 |
| `targets[].encode` | 否 | 写入形态；默认按 `format` 决定：json/json5 → `json`，marker/pattern → `raw` |

### 5.2 规则

- 同一 `fact` 可被多个 Target 引用；同一文件可有多个 Target。
- 不允许重复 Target（同 `file` + 同 `path`/`marker`/`pattern`）。
- 值里不得有换行（用 `\n` 转义）；不得为 `null`、数组、嵌套对象。
- 值形似密钥（`AKIA…`、`ghp_…`、`-----BEGIN … PRIVATE KEY-----`）直接拒绝：这类值不该进仓库。
- 配置本身任何一项不合法 → `E_CONFIG`，退出码 2，不做部分执行。

---

## 6. 定位器

一个 Target 只用一种定位方式。选择顺序：**路径 > 标记 > 通配符**。

### 6.1 路径（`json` / `json5`）

```ebnf
path     = segment { "." segment } ;
segment  = key [ selector ] ;
selector = "[" ( name | "#" index | key "=" value ) "]" ;
```

| 写法 | 语义 |
|---|---|
| `a.b.c` | 逐层进入对象 |
| `arr[api_base]` | 裸名：匹配元素中的 `name` 字段（元素是字符串时匹配其值） |
| `arr[api_base].value` | 匹配后再取字段 |
| `arr[k=v]` | 显式字段匹配（`name` 以外的字段用这个） |
| `arr[#2]` | 显式下标，`#` 前缀与名字区分 |

规则：

- 穿过数组必须给选择器，否则 `E_CONFIG`。
- 裸名匹配时元素没有 `name` 字段 → `E_CONFIG`。
- 重复 key、命中多于一处 → `blocked: ambiguous`。
- 路径不支持模糊匹配（`*` 是 `pattern` 适配器的语法）。

扫描器要求（只定位，不解析）：跳过 `//` 与 `/* */` 注释；支持无引号 key、单引号、尾逗号、BOM、值跨行；字符串内的转义不误判边界。

### 6.2 标记（`marker`）

用于**任何带注释的文本文件**：文档、代码、Dockerfile、Makefile。

语法固定，两段：`[名字]值[/名字]`，整体放在注释里。

| 文件类型 | 注释符 | 写法 |
|---|---|---|
| `.md` `.html` `.htm` `.xml` `.svg` `.vue` | `<!-- -->` | `<!--[app.version]-->2.4.0<!--[/app.version]-->` |
| `.js` `.ts` `.ets` `.jsx` `.java` `.kt` `.rs` `.go` `.c` `.cpp` `.cs` `.swift` `.php` | `//` | `// [app.version]2.4.0[/app.version]` |
| `.py` `.rb` `.sh` `.yaml` `.yml` `.toml` `.ini` `.conf` `.properties` `.mk` `Dockerfile` | `#` | `# [app.version]2.4.0[/app.version]` |

规则：

- 名字默认等于 `fact`，可用 `marker` 字段覆盖。
- **值不跨行**，且不得包含 `[/名字]`。
- 同一名字在一个文件里可出现多对标记，共用同一个 Slot，**全部必须相等**。
- 标记不成对、出现嵌套、值含闭合符 → `blocked: ambiguous`。
- 扩展名不在上表 → `E_CONFIG`（不猜注释符）。
- 只替换值，注释符与方括号原样保留。

Markdown 渲染后标记不可见，这是选择注释包裹的原因。

### 6.3 通配符（`pattern`）

用于既无结构、也无注释可挂的纯文本（`LICENSE`、`.env`、CSV）。

模板里**恰好一个** `*`，代表被管理的那段值；其余字符是字面量。

| 模板 | 命中 | 捕获 |
|---|---|---|
| `APP_VERSION=*` | `APP_VERSION=1.9.0` | `1.9.0` |
| `version = "*"` | `version = "2.4.0"` | `2.4.0` |
| `Copyright (c) *` | `Copyright (c) 2020-2026` | `2020-2026` |

匹配规则：

- 先定位字面量前缀（首次出现），再从该处向后**最短**匹配到下一个字面量片段；`*` 位于末尾时匹配到行尾（不含换行）。
- 同一模板在文件中出现多次 → `blocked: ambiguous`；一次都没有 → `blocked: missing`。
- 不做转义：模板中的 `*` 只有这一个含义，需要字面量 `*` 时改用 `marker`。
- 报告恒标 `lossy: true`。
- 限制：模板 ≤ 256 字符、文件 ≤ 1 MiB。

这是**通配符**而非正则：没有字符类、量词、分组、回溯。真实场景（许可证年份、`.env` 键值）只需要"前后缀夹一段"，一个 `*` 就够。选择它不是因为实现成本，而是因为**可判定**：任何模板的匹配结果唯一且可解释，用户写不出跨行或灾难性回溯的表达式。

---

## 7. 判定

### 7.1 三种状态

| 状态 | 含义 | 退出码 |
|---|---|---|
| `ok` | 文件值 == 事实值 | 0 |
| `drift` | 文件值 != 事实值，且可安全重写 | 1 |
| `blocked` | 无法安全处理，需要人 | 2 |

`blocked` 必带 `code`：

| code | 触发 |
|---|---|
| `missing` | 定位不到（路径不存在 / 没有标记 / 通配符无命中） |
| `ambiguous` | 命中多处、重复 key、标记不成对 |
| `tampered` | `--require-clean` 下检测到受管区间自上次提交后被改动 |
| `protected` | 文件属于保护清单（§9） |
| `encoding` | 非 UTF-8 或含非法序列 |
| `too_large` | 超过 `maxFileBytes`（默认 2 MiB） |

### 7.2 退出码

| 码 | 含义 | 调用方该做什么 |
|---|---|---|
| 0 | 全部一致 | 继续 |
| 1 | 存在 `drift` | 跑 `facts sync` |
| 2 | 存在 `blocked`，或配置/环境错误 | 停下，交人 |

**状态与退出码是同一套分类**，不另设映射表。

### 7.3 `--require-clean`（防覆盖）

默认 `sync` 直接重写漂移位置。加 `--require-clean` 后，写入前先用 git 作基线：

| 当前文件值 vs `git show HEAD:<file>` | 判定 |
|---|---|
| 相等（提交后没人动过这个区间） | `drift`，可写 |
| 不等（有人改过） | `blocked: tampered`，拒绝写入 |

不需要额外的锁文件：git 里已有更准确的记录，且不会出现"锁与文件谁更新"的一致性问题。

`--require-clean` 在非 git 仓库中报 `E_ENV`。

---

## 8. 写回

### 8.1 原则

1. 先算全部 Target 的 Span，**全部成功才进入写入阶段**；有任何 `blocked` 就整体不写。
2. 每个文件只在内存里拼一次：多个 Span 按偏移倒序替换。
3. 写临时文件（同目录、随机后缀）→ `fsync` → `rename` 覆盖。中断不会留下半文件。
4. 保留 BOM、保留原行尾符（CRLF 不转 LF）。
5. 同一文件多 Slot 的判定互不影响。

### 8.2 幂等

`sync` 之后再 `sync`，写入字节数必须为 0；`check(sync(x))` 必须全 `ok`。

### 8.3 编码

默认按格式决定：json/json5 用 `json`，marker/pattern 用 `raw`。可用 `encode` 字段显式覆盖。

编码为 `json` 时：

| 事实类型 | 写入形态 |
|---|---|
| 字符串 | 沿用原 token 的引号 `"` 或 `'`，必要时转义 |
| 数字 | 原样数字 |
| 布尔 | `true` / `false` |

编码为 `raw` 时不加引号、不转义，用于 `LICENSE`、`.env`、代码里的裸值。

---

## 9. 保护与拒绝

以下情况**报错，不静默跳过**——绑到这些文件属配置错误，必须暴露。

| 类别 | 规则 |
|---|---|
| 锁文件 | `package-lock.json`、`pnpm-lock.yaml`、`yarn.lock`、`poetry.lock`、`Pipfile.lock`、`uv.lock`、`Cargo.lock`、`go.sum`、`composer.lock`、`Gemfile.lock` |
| 生成物 | 前 5 行含 `@generated`、`DO NOT EDIT`、`Code generated by`、`此文件由…自动生成` |
| 依赖目录 | `node_modules/`、`vendor/`、`.venv/`、`Pods/`、`third_party/` |
| 二进制 | 扩展名清单，或前 8 KiB 含 NUL |
| 超大 | 超过 `maxFileBytes` |
| 越界 | 解析后路径不在仓库根内，或经符号链接逃逸 |
| 编码 | 非 UTF-8 |

---

## 10. CLI

```
facts check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
facts sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
facts get     <key> [--json]
facts list    [--files] [--json]
facts set     <key>=<value> [--type string|number|boolean]
facts unset   <key> [--cascade]
facts attach  <file> --fact <key> [--format …] [--path …] [--pattern …] [--marker …] [--append] [--sync]
facts detach  <file> [--fact <key>]
facts describe
```

### 10.1 命令一览

| 组 | 命令 | 写 | 作用 |
|---|---|---|---|
| 运行 | `check` | 否 | 判定并报告 |
| 运行 | `sync` | 目标文件 | 修复 `drift`；有 `blocked` 时整体不写 |
| 运行 | `describe` | 否 | 能力清单 |
| 事实 | `set` | 配置 | 新增或修改事实（upsert） |
| 事实 | `unset` | 配置 | 删除事实 |
| 事实 | `get` | 否 | 查一个事实，及它在每个受管文件的当前值 |
| 事实 | `list` | 否 | 列出全部事实；`--files` 列出全部受管文件 |
| 文件 | `attach` | 配置（可选目标文件） | 把文件纳入维护 |
| 文件 | `detach` | 配置 | 把文件移出维护 |

维护命令只改 `facts.json`，不改目标文件（`attach --append/--sync` 是显式例外）。

### 10.2 事实维护

```sh
facts set app.version=2.4.0                 # 新增或覆盖，默认字符串
facts set build.retries=3 --type number
facts set feature.newHome=true --type boolean
facts unset app.legacyBase                  # 仍被引用则拒绝，见 §10.5
facts unset app.apiBase --cascade           # 连同相关文件登记一起删
facts get app.version
facts list                                  # 全部事实
facts list --files                          # 全部受管文件
```

`facts get <key>` 是"查一个字段维护了哪些文件、内容对不对"的只读视图：

```
app.version = "2.4.0"
  package.json            json     "2.4.0"   ok
  AppScope/app.json5      json5    '1.9.0'   drift
  entry/.../string.json   json     "2.4.0"   ok
  README.md               marker   —         missing

3 files: 2 ok, 1 drift, 1 missing
```

`facts list`：

```
app.version      "2.4.0"     4 files
ui.brandColor    "#007AFF"   1 file
```

`facts list --files`：

```
package.json                     json     version
AppScope/app.json5               json5    app.versionName
entry/.../string.json            json     string[api_base].value
README.md                        marker   app.version
docs/conf.py                     pattern  version = "*"
```

`set` 与 `unset` 是幂等的：重复设置同值不写盘；`unset` 不存在的 key 视为 noop，退出 0（便于脚本与 Agent 反复调用）。

### 10.3 文件维护

```sh
# 登记一个已有值的文件（自动推断格式）
facts attach AppScope/app.json5 --fact app.version --path app.versionName

# 登记一个文档，并在文末补一行标记
facts attach CHANGELOG.md --fact app.version --append

# 登记后立刻对齐该文件
facts attach README.md --fact app.version --sync

# 只注销某个事实在该文件的登记
facts detach README.md --fact app.version

# 注销整个文件（不再维护，文件内容保持原样）
facts detach legacy/old.md
```

`attach` 的规则：

| 参数 | 规则 |
|---|---|
| `--format` | 默认 `auto`：`.json`→json，`.json5`/`.jsonc`→json5，扩展名在注释表内→marker，其余必须给 `--pattern`，否则 `E_FORMAT` |
| `--path` | json/json5 必需 |
| `--pattern` | `pattern` 格式必需 |
| `--marker` | marker 可选，默认等于 fact key |
| `--replace` | 已存在同定位登记时覆盖；否则 `E_DUPLICATE` |
| `--append` | 仅 marker：定位不到时在文件末尾追加标记行并写入值（锚点确定，不猜位置） |
| `--sync` | 登记后立即对本次登记执行一次修复 |

`attach` 默认**只登记不写目标文件**，并立即做一次预检，输出 `ok` / `drift` / `missing`。这保证"加进来"这个动作永远是可预览、可撤销的。

`detach` 只删登记，**绝不回滚文件内容**——取消维护不等于恢复旧值。目标不存在时视为 noop，退出 0。

### 10.4 配置写回

所有变更命令共用一个 writer：

1. 读入 → 改内存 → 校验（与 `check` 同一套校验）→ 原子写。
2. 输出规范形：`facts` 按 key 升序，`targets` 按 `(file, fact, locator)` 升序；2 空格缩进、LF、结尾换行。
3. 无实质变化则不写盘（mtime 不变），保证幂等。
4. 校验失败则完全不写，退出 2。
5. `--dry-run` 打印将产生的 diff，不写盘；对 `set` / `unset` / `attach` / `detach` 均可用。

因此 `facts.json` 既可以手改，也可以命令改，两种方式产出同一个规范形，不会互相打架。

### 10.5 引用完整性

| 操作 | 规则 |
|---|---|
| `set` | 新增或覆盖；覆盖不检查引用 |
| `unset` | 仍被 Target 引用 → `E_IN_USE`；`--cascade` 一并删除这些 Target |
| `attach` | 引用的 fact 必须存在 → 否则 `E_NOT_FOUND` |
| `attach` 重复 | 同 `file` + 同定位已存在 → `E_DUPLICATE`；`--replace` 覆盖 |
| `detach` | 无前置条件；删除登记不影响目标文件 |

### 10.6 通用标志

| 标志 | 作用 |
|---|---|
| `--json` | 单行紧凑 JSON 输出 |
| `--paths <p>...` | 只处理这些文件（前缀匹配），供 hook 增量调用 |
| `--fact <k>...` | 只处理这些事实（`check` / `sync` / `get`） |
| `--dry-run` | 只报告将改什么，不写盘 |
| `--hook` | 输出一行决策 JSON，供宿主 hook 判定（退出码不变） |

### 10.7 文本输出

```
drift    package.json#version                  "1.9.0" → "2.4.0"
drift    AppScope/app.json5#app.versionName    '1.9.0' → '2.4.0'
drift    README.md#app.version                 v1.9.0 → v2.4.0
blocked  docs/conf.py#pattern                    ambiguous: 命中 2 处
4 slots: 3 drift, 1 blocked
```

按 `file` 再按定位串排序，码点比较，不用 locale。

### 10.8 JSON 输出

```json
{
  "schema": 1,
  "tool": "facts",
  "version": "2.0.0",
  "command": "check",
  "ok": false,
  "summary": { "ok": 12, "drift": 1, "blocked": 1 },
  "slots": [
    {
      "id": "package.json#version",
      "state": "drift",
      "fact": "app.version",
      "file": "package.json",
      "format": "json",
      "locator": "version",
      "lossy": false,
      "from": "\"1.9.0\"",
      "to": "\"2.4.0\"",
      "next": "facts sync"
    },
    {
      "id": "docs/conf.py#pattern",
      "state": "blocked",
      "code": "ambiguous",
      "hint": "通配符命中 2 处，请收紧 pattern",
      "next": null
    }
  ]
}
```

约定：`from` / `to` 是原始 token（含引号），不是解码后的值；`slots` 只含非 `ok` 项；字段只增不删。

维护命令共用同一个信封，`slots` 换成命令自身的结果：

```json
{ "schema": 1, "tool": "facts", "version": "2.0.0", "command": "attach", "ok": true,
  "changed": true,
  "slot": { "id": "README.md#app.version", "fact": "app.version", "state": "drift", "to": "v2.4.0" } }
```

`changed` 表示配置文件是否实际被改写（`--dry-run` 下恒为 `false`）。

### 10.9 错误码

| code | 触发 | 退出码 |
|---|---|---|
| `E_CONFIG` | 配置不合法：schema、version、路径文法、格式未知 | 2 |
| `E_ARGS` | 命令行参数缺失或互斥（如 json 未给 `--path`） | 2 |
| `E_NOT_FOUND` | `attach` 引用的 fact 不存在 | 2 |
| `E_DUPLICATE` | 同文件同定位重复登记，且未给 `--replace` | 2 |
| `E_IN_USE` | `unset` 的事实仍被引用，且未给 `--cascade` | 2 |
| `E_FORMAT` | 无法推断格式，或扩展名不在注释表内 | 2 |
| `E_ENV` | `--require-clean` 但不在 git 仓库 | 2 |
| `E_IO` | 读写失败 | 2 |

### 10.10 `--hook` 输出

allow 时 stdout 为空；否则一行：

```json
{"schema":1,"decision":"block","code":"drift","reason":"3 slots drifted","fix":"facts sync"}
```

`blocked` 时 `code` 为具体原因，`fix` 为 `null`。宿主把退出码 1/2 映射为拦截即可。

---

## 11. Agent 与 Hook 集成

### 11.1 Agent 工作流

```
1. facts describe                        # 一次性：拿到命令、状态、错误码、限制
2. facts check --paths <edited...> --json
3. exit 1 → facts sync --paths <edited...>
   exit 2 → 把 slots[].hint 报告给人
4. facts check --json                    # 必须 exit 0
```

### 11.2 面向 Agent 的约束

| 约束 | 实现 |
|---|---|
| 可解析 | 永远有 `schema` 字段；JSON 模式无颜色、无进度 |
| 省 token | 默认只输出非 `ok` 槽位 |
| 幂等 | `sync` 重复调用 0 写入 |
| 可自愈 | 每个失败带 `code` 与 `hint`，可执行项带 `next` |
| 不猜参数 | `describe` 给出全部能力与限制 |
| 单一入口 | 只有 CLI，无 SDK、无 MCP；Agent 用子进程调用 |
| 不覆盖人 | `--require-clean` 把"有人手改"变成 `blocked` |
| 维护可控 | `attach` / `detach` 只改配置、不碰目标文件；所有变更支持 `--dry-run` 预演 |

### 11.3 Hook 挂载

hook 不需要独立子命令，宿主直接调 `check`：

| 事件 | 建议命令 | 退出码处理 |
|---|---|---|
| 编辑后 | `facts check --paths <file> --hook` | 1/2 仅提示，不阻断 |
| 提交前 | `facts check --hook` | 1/2 阻断 |
| CI | `facts check --json` | 1/2 失败 |
| Agent 结束前 | `facts check --hook` | 1/2 阻断 |

拦截点应放在"能阻止后果"的位置：编辑后阻断没有意义（文件已落盘），提交前与 Agent 收尾才是闸门。

hook 模式**从不写盘**，也不在 `check` 里做任何修复。

---

## 12. 覆盖范围

三种定位方式覆盖了文本文件的全部情况，差别只在"这个文件有没有结构、有没有注释"：

| 文件 | 方式 | 写法 |
|---|---|---|
| `package.json`、`app.json5`、`element/*.json`、`locales/*.json`、`openapi.json` | 路径 | `version`、`app.versionName`、`string[app_name].value` |
| `README.md`、`CHANGELOG.md`、`docs/**`、`*.html` | 标记 | `<!--[app.version]-->…<!--[/app.version]-->` |
| `Dockerfile`、`Makefile`、`*.sh`、`*.py` | 标记 | `# [app.version]…[/app.version]` |
| `*.ts`、`*.ets`、`*.go`、`*.java` | 标记 | `// [app.version]…[/app.version]` |
| `LICENSE`、`.env`、`.env.example`、纯文本 | 通配符 | `Copyright (c) *`、`APP_VERSION=*` |

**不支持结构化路径**的格式（YAML、TOML、XML、HCL、INI）：本版不做。需要管理它们的值时，用标记写在注释旁，或用通配符。原因见 §13。

---

## 13. 非目标

| 不做 | 原因 |
|---|---|
| 二进制文档 | 需要格式级解析与重排版，风险与体积不成比例 |
| 锁文件、生成物 | 由工具产出，回改会被下次生成覆盖，且破坏其校验语义 |
| YAML / TOML / XML / HCL 的结构化定位 | 注释与顺序保留需要完整 CST，零依赖下必然出错；宁可暂不支持，也不写半成品解析器 |
| 双向同步 | 需要定义"谁对"，无解 |
| 从模板生成文件 | 属于生成器与脚手架的职责 |
| 格式化 / 重排序 | 与 formatter 冲突，diff 噪声不可控 |
| 语义展开（`$r()` 等） | 需要编译期信息 |
| 路径通配符 / 模糊定位 | 破坏唯一命中，判定退化为猜测 |
| 完整正则表达式 | 需要正则引擎；真实场景只需"前后缀夹一段"，用 `pattern` 的单个 `*` 覆盖 |
| 多文件互校（无中心源） | 权威关系不明确，冲突无法裁决 |
| MCP / SDK | 多一套契约就多一处漂移；CLI 足够 |

---

## 14. 安全与并发

| 威胁 | 缓解 |
|---|---|
| 配置指向仓库外 | 路径解析后必须位于仓库根内；符号链接不跟随 |
| 值注入换行破坏文件 | 一律走 encode，禁止原始拼接；含换行的值直接拒绝 |
| 密钥进仓库 | 值形态匹配已知密钥模式即拒绝 |
| 超大 / 二进制拖慢 | 尺寸上限 + NUL 嗅探 → `blocked` |
| 通配符模板过长 | 模板 ≤ 256 字符、文件 ≤ 1 MiB，命中唯一才继续 |
| 并发写同一文件 | 临时文件 + `rename` 原子替换；不做建议锁（锁本身会引入一致性负担） |
| TOCTOU | 写入前重算文件哈希，与读取时不一致则放弃并报 `E_IO` |

---

## 15. 测试与验收

| 层次 | 内容 |
|---|---|
| 单元 | 路径文法、Span 计算、encode、状态判定 |
| 属性 | `decode(encode(v)) == v`；`sync` 幂等；**区间外字节哈希不变** |
| 黄金文件 | 每种格式 × 边界：注释、单引号、无引号 key、尾逗号、跨行值、重复 key、BOM、CRLF、标记重复/不成对 |
| 保护 | 锁文件、生成物、二进制、非 UTF-8 各一条，断言为 `blocked` 而非跳过 |
| 维护 | `attach`→`check`→`sync`→`detach` 全流程；`set`/`unset` 往返；配置规范形稳定（连续两次改同值不写盘） |
| 完整性 | `unset` 被引用的事实报 `E_IN_USE`；`--cascade` 级联删除；`attach` 重复报 `E_DUPLICATE`；`--replace` 覆盖 |
| 接管 | `attach --append` 在文末追加标记并写入；`attach --sync` 立即对齐；`detach` 不改目标文件内容 |
| 并发 | 8 进程并行 `sync`，断言最终一致、无半文件 |
| 增量 | `--paths` 命中 1 文件时 < 30ms；无命中 < 15ms |

**验收**：在一份真实仓库上人为制造 5 处不一致，`check` 必须全部列出；`sync` 后 `git diff` 只包含受管值；再 `check` 退出 0。

全部用例以 `go test ./...` 运行，不放独立的测试脚本；黄金数据放 `testdata/`，与代码一起评审。

---

## 16. 实现与交接

### 16.1 语言：Go

代码全部由 AI 生成、人只审设计，因此选型的权重与常规项目不同：

| 约束 | 结论 |
|---|---|
| 目标机不保证运行时、要单文件 | Go 原生静态编译 |
| hook 启动 < 30ms | Go 冷启约 3ms |
| 代码由 AI 写、人不逐行审 | Go 语法小、错误局部、编译反馈快，AI 迭代收敛最稳 |
| 只需 Linux / macOS，开发机是 M2 Mac | `GOOS`/`GOARCH` 交叉编译，不需要 Docker 或 WSL |
| 零第三方库 | 标准库覆盖 JSON、flag、testing、文件操作 |

工程约束：

- Go 1.22+，`go.mod` 中没有任何 `require`。
- `CGO_ENABLED=0`，保证静态链接。
- 参数解析用标准库 `flag`，不引 CLI 框架。
- 定位方式仍是三种：路径、标记、单星通配符。标准库自带 `regexp`，但**不用**——通配符可判定、无回溯、写不出跨行或灾难性表达式，与"歧义即错误"一致。

### 16.2 目标平台

| GOOS/GOARCH | 产物 |
|---|---|
| `darwin/arm64` | `facts-darwin-arm64`（开发机原生） |
| `darwin/amd64` | `facts-darwin-amd64` |
| `linux/amd64` | `facts-linux-amd64` |
| `linux/arm64` | `facts-linux-arm64` |

全部 `CGO_ENABLED=0`，产物为静态单文件。Windows 不在本轮范围。

### 16.3 预算

| 指标 | 目标 |
|---|---|
| 二进制（`-s -w -trimpath`） | ≤ 4 MB |
| 冷启动 `facts describe` | ≤ 10 ms |
| 全量 `check`（50 文件 / 500 槽位） | ≤ 150 ms |

### 16.4 工程结构

```
facts/
  go.mod
  cmd/facts/main.go        入口：装配、退出码
  internal/
    cli/                   命令与标志
    config/                facts.json 读写与校验
    model/                 Fact / Target / Slot / State
    locate/                json.go · marker.go · pattern.go
    write/                 splice + 原子替换
    report/                text / json 渲染
    vcs/                   --require-clean（git）
    errs/                  错误码
  testdata/                黄金用例
```

规则：

- 依赖单向：`cli → locate|write|report → model`；`model` 不依赖任何包。
- 不用 `init()`、不用反射、不用全局可变状态。
- 包内只导出必要符号。

### 16.5 构建与发布

```sh
for os in darwin linux; do
  for arch in arm64 amd64; do
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 \
      go build -trimpath -ldflags "-s -w -X main.version=$TAG" \
      -o dist/facts-$os-$arch ./cmd/facts
  done
done
```

产物命名 `facts-<os>-<arch>`；需要仓库内即用的项目可另存一份到 `tools/bin/`。

### 16.6 交接给 AI 实现者

代码全部由 AI 生成，所以交接必须写成**可判定的契约**，而不是描述性文档。

**完成定义（DoD）**

1. `go vet ./...` 与 `go test ./...` 全绿。
2. `testdata/` 中每个用例是"输入文件 + `facts.json` + 期望输出（含退出码）"的三元组，全部通过。
3. 在示例仓库上 `facts check` 的输出与 §18.A 逐字一致。

**禁止事项**

- 不新增第三方依赖；不改动本文规定的命令名、标志名、错误码、状态名。
- 不发明文档未覆盖的行为：遇到缺口，在 `TODO.md` 记一条并停下，不自行决定。
- 不引入 `init()`、反射、全局状态。
- 子进程只允许一处：`--require-clean` 调 `git`，必须直调（不经 shell），参数全为常量。

**验收用例（每条必须有对应测试）**：可执行清单见 [`TASK.md`](TASK.md) §8.2，共 12 条，本文不重复维护。

**回归门槛**：任何改动都要跑全量测试，不得为通过而修改测试。

**规模红线**（触线即视为设计失控，回到评审而不是继续加代码）

| 红线 | 阈值 |
|---|---|
| 实现代码 | ≤ 1200 行（不含测试）；当前设计约 600–900 行 |
| 命令数 | ≤ 9 |
| 配置文件 | 1 个 |
| 第三方依赖 | 0 个 |
| 常驻进程 / 缓存 / 索引 | 不允许 |
| 定位语法种类 | 3 种（路径 / 标记 / 通配符） |

理由：这个工具的价值来自"一次执行、可预测、可回滚"。每增加一个机制，测试矩阵翻倍，而 AI 一次会话能改对的范围不变；越过红线后，返工成本会超过它解决的问题。

### 16.7 原型

现有 [`prototype/facts.mjs`](prototype/facts.mjs) 是 JS 探针，只作行为参考：它验证了"定位 + splice"可行，实现按本节重写。

---

## 17. 里程碑

| 阶段 | 交付 | 估时 |
|---|---|---|
| M0 ✅ | 探针原型：json/json5 定位 + splice + check/sync + 幂等 | 已完成 |
| M1 | Go 工程骨架、配置解析与校验、json/json5 扫描器、三态判定、`check`/`sync`、原子写、JSON 输出 | 1.5 天 |
| M2 | marker 与 pattern 适配器、保护清单、`--paths`、`--fact`、`--hook`、`--require-clean`、`describe` | 1 天 |
| M3 | 维护命令：`set`/`unset`/`get`/`list`/`attach`/`detach`、配置规范形 writer、引用完整性、`--append`/`--sync` | 1 天 |
| M4 | 测试补齐（属性 + 黄金 + 并发 + 维护流程）、交叉编译与发布流水线、接入示例 | 1 天 |

规模目标：核心实现 ≤ 600 行（不含测试），零运行时依赖。

---

## 18. 附录

### A. 端到端

```
package.json                     version: "1.9.0"
AppScope/app.json5               app.versionName: '1.9.0'
entry/.../base/element/string.json  string[api_base].value
README.md                        当前版本 <!--[app.version]-->v1.9.0<!--[/app.version]-->
```

```sh
$ facts check
drift  package.json#version                 "1.9.0" → "2.4.0"
drift  AppScope/app.json5#app.versionName   '1.9.0' → '2.4.0'
drift  entry/.../string.json#string[api_base].value  "https://old…" → "https://api.globex.com"
drift  README.md#app.version                v1.9.0 → v2.4.0
4 drift

$ facts sync
4 slots written across 4 files

$ facts check
all consistent
```

写回后 `app.json5`：

```json5
{
  "app": {
    // 应用版本，必须与 package.json 一致
    versionName: '2.4.0', // 单引号与注释保留
    versionCode: 1000000,
  },
}
```

### A2. 维护一遍

```sh
# 新增一个事实
$ facts set 'ui.brandColor=#007AFF'
$ facts set build.retries=3 --type number

# 纳管一个新文件：只登记，不改文件，立刻预检
$ facts attach CHANGELOG.md --fact app.version
slot  CHANGELOG.md#app.version   missing
hint  使用 --append 在文末补标记，或手工添加 [app.version] 标记

# 补上标记并立即对齐
$ facts attach CHANGELOG.md --fact app.version --append --sync
slot  CHANGELOG.md#app.version   ok (appended at line 42)

# 查看一个事实的完整分布
$ facts get app.version
app.version = "2.4.0"
  package.json                 json    "2.4.0"   ok
  AppScope/app.json5           json5   '2.4.0'   ok
  CHANGELOG.md                 marker  v2.4.0    ok
3 files: 3 ok

# 不再维护某个文件：只删登记，文件内容不动
$ facts detach legacy/old.md
detached 1 target

# 删事实：仍被引用则拒绝
$ facts unset app.version
error  E_IN_USE  app.version 仍被 3 个文件引用，使用 --cascade 一并删除
```

### B. 配置 Schema（节选）

```json
{
  "type": "object",
  "required": ["version", "facts"],
  "additionalProperties": false,
  "properties": {
    "version": { "const": 1 },
    "facts": {
      "type": "object",
      "propertyNames": { "pattern": "^[a-z0-9]+(\\.[a-z0-9]+)*$" },
      "additionalProperties": { "type": ["string", "number", "boolean"] }
    },
    "targets": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["fact", "file", "format"],
        "additionalProperties": false,
        "properties": {
          "fact": { "type": "string" },
          "file": { "type": "string" },
          "format": { "enum": ["json", "json5", "marker", "pattern"] },
          "path": { "type": "string" },
          "marker": { "type": "string" },
          "pattern": { "type": "string" },
          "encode": { "enum": ["json", "raw"] }
        }
      }
    }
  }
}
```

### C. 完整标志表

| 命令 | 标志 | 默认 |
|---|---|---|
| `check` | `--json` `--paths` `--hook` | 文本输出，全量 |
| `sync` | `--json` `--paths` `--dry-run` `--require-clean` | 写入，不校验 git |
| `describe` | `--json` | 文本 |
