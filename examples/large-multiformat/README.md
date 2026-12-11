# 大规模多格式示例（100 文件 / 100 事实）

模拟一个真实开源 monorepo 的受管事实规模，用于检验 factcli 在“多文件、多格式、大量无关内容”
下的正确性、确定性与幂等性。

## 数据规模

| 项目 | 数量 |
|---|---|
| 独立受管文件 | **100** |
| 事实（facts） | **100** |
| Target | 100（每文件 1 个受管位置） |
| 文件格式 | JSON 15 / JSON5 15 / inline 40 / pattern 30 |

目录结构：`apps/`、`services/`、`web/`、`themes/`、`docs/`、`config/`，
覆盖 20 个模块（web、api、worker、auth、billing…），每个模块 5 个事实
（version / codename / retries / enabled / color）。

## 无关内容与干扰项

每个文件都插入了与受管事实无关的内容，用于验证 factcli **只改目标值、不碰其它字节**：

- JSON/JSON5：无关 key、嵌套对象、依赖列表、注释、旧版本字段（`legacyVersion: "9.9.9"`）。
- Markdown/HTML/代码：无关段落/注释，以及**未登记 fact 的伪标记**
  `{facts.legacy.<module>.<name>:0.0.1}`、`{{facts...}}`、`[facts...]` 等干扰文本。
- pattern 文件：旧配置行、相似但不相邻的前缀（如 `legacy-version`）、无关配置项。
- 部分 JSON 文件包含约 20 KB 的无意义 padding 字段，用于文件规模/扫描边界验证。

## 使用

```sh
cd examples/large-multiformat

facts check                 # 100 slots: 100 ok（本示例初始一致）
facts list                  # 100 个事实
facts list --files | wc -l  # 100
facts sync                  # all consistent，且零字节写入
facts check --json          # summary.ok = 100
```

## 自动化测试

`internal/cli/example_large_test.go` 会：

1. 断言 `check --json` 退出 0 且 `summary.ok = 100`、无 drift/blocked；
2. 对整棵目录做哈希快照，执行 `sync` 后断言**所有文件字节完全不变**（幂等 + 无关内容零改动）；
3. 断言受管文件数恰好为 100。

## 修改示例

该示例刻意保持“初始全一致”；若要演示 drift/修复，可修改任一受管值后执行
`facts check`（退出 1）→ `facts sync`（修复并自动复核）。事实权威值在 `facts.json5`。
