# factcli

**Deterministic Fact Synchronization CLI.**

`factcli` 保证仓库中同一个事实（版本号、API 地址、品牌色……）在所有出现的位置
逐字节一致。唯一权威值写在仓库根的 `facts.json`，每条 Target 声明"哪个文件的
哪个位置对应哪个事实"，`check` 判定，`sync` 只替换目标值的字节区间。

- **零格式损失**：不重新序列化文件。注释、缩进、key 顺序、引号风格、BOM、CRLF 原样保留。
- **可判定**：每个位置只会是 `ok` / `drift` / `blocked` 之一，对应退出码 0 / 1 / 2。
- **只读默认**：只有 `sync` 写目标文件；维护命令只改 `facts.json`。
- **零依赖**：Go 1.22+，仅标准库，单一静态二进制；不常驻、不建索引、不联网。

## 构建

```sh
go build -trimpath -ldflags "-s -w -X main.version=0.0.1.a" -o dist/facts ./cmd/facts
```

## 快速开始

```sh
# 1. 定义事实
facts set app.version=2.4.0

# 2. 把文件位置登记为事实的受管副本
facts attach package.json --fact app.version --path version
facts attach README.md --fact app.version --append

# 3. 检查与修复
facts check
facts sync
```

`facts.json` 示例：

```json
{
  "version": 1,
  "facts": {
    "app.version": "2.4.0"
  },
  "targets": [
    { "fact": "app.version", "file": "package.json", "format": "json", "path": "version" },
    { "fact": "app.version", "file": "README.md", "format": "marker" }
  ]
}
```

## 命令

| 命令 | 作用 | 写入 |
|---|---|---|
| `check` | 判定并报告 | 否 |
| `sync` | 修复 `drift`（有 `blocked` 时整体不写） | 目标文件 |
| `get` | 查一个事实及其文件状态 | 否 |
| `list` | 列出事实或受管文件 | 否 |
| `set` | 新增或更新事实 | `facts.json` |
| `unset` | 删除事实 | `facts.json` |
| `attach` | 登记文件定位关系 | `facts.json` |
| `detach` | 移除文件定位关系 | `facts.json` |
| `describe` | 输出工具能力与约束 | 否 |

定位方式三种：JSON/JSON5 结构路径、`[name]value[/name]` 标记、单 `*` 通配符。
判定失败必带稳定错误码与可执行的下一步，便于 Agent / Hook 集成。

## 仓库结构

```
cmd/facts/          入口：装配、退出码
internal/
  cli/              命令与标志、退出码
  config/           facts.json 读写与校验
  model/            Fact / Target / Slot / Span / State
  locate/           json.go · marker.go · pattern.go
  check/            统一状态判定
  write/            字节区间替换 + 原子写
  report/           text / json 渲染
  vcs/              --require-clean 所需的 Git 基线
  errs/             稳定错误码
testdata/           黄金用例
docs/               设计文档与原型
```

依赖方向：`cli → config|check|write|report|vcs → model`；`model` 不依赖任何内部包。

## 文档

- [docs/DESIGN.md](docs/DESIGN.md)：设计文档 2.0（定稿）
- [docs/TASK.md](docs/TASK.md)：实现任务书（实现依据）
- [docs/prototype/facts.mjs](docs/prototype/facts.mjs)：早期 JS 探针，仅作行为参考

## 版本策略

版本号形如 `0.0.x.a`，发布后**只允许修改 `x` 位的数字**（例如 `0.0.1.a` → `0.0.2.a`）。
`describe --json` 的 `version` 与 `-ldflags -X main.version` 注入值一致。

## 边界

`factcli` 不是项目知识库、代码索引器或 Agent 记忆系统，也不决定修改哪些模块。
它的唯一职责是：**管理仓库中重复事实的一致性**。
