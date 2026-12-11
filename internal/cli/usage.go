// 本文件集中维护 CLI 的用法说明（--help / --version / 错误提示）。
package cli

import (
	"fmt"
	"io"
)

// usageText 是 facts 的完整用法说明。
const usageText = `facts —— 确定性事实同步 CLI

用法:
  facts <命令> [参数]

命令:
  check    检查事实一致性（只读）
  sync     修复 drift（写入目标文件）
  get      查询一个事实及其文件状态（只读）
  list     列出事实或受管文件（只读）
  set      新增或更新事实（写事实文件）
  unset    删除事实（写事实文件）
  attach   登记文件定位关系（写事实文件；--append/--sync 写目标文件）
  detach   移除文件定位关系（只写事实文件）
  describe 输出工具能力与约束（只读）

全局选项:
  --config <file>   指定标准事实文件（默认自动发现 facts.json5 / facts.json）
  --help, -h        显示本帮助
  --version, -V     显示版本号

常用参数:
  check   [--json] [--paths <p>...] [--fact <k>...] [--hook]
  sync    [--json] [--paths <p>...] [--fact <k>...] [--dry-run] [--require-clean]
  get     <key> [--json]
  list    [--files] [--json]
  set     <key>=<value> [--type string|number|boolean] [--dry-run] [--json]
  unset   <key> [--cascade] [--dry-run] [--json]
  attach  <file> --fact <key> [--format ...] [--path ...] [--pattern ...]
                  [--replace] [--append] [--sync] [--dry-run] [--json]
  detach  <file> [--fact <key>] [--dry-run] [--json]
  describe [--json]

退出码:
  0  全部一致
  1  存在 drift（运行 facts sync 修复）
  2  存在 blocked，或配置/参数/环境错误（停止并交人处理）

文档: https://github.com/caseSHY/factcli/blob/main/README.md
`

// printUsage 输出全局用法说明。
func printUsage(out io.Writer) {
	_, _ = fmt.Fprint(out, usageText)
}

// isCommand 报告 name 是否为已实现的顶层命令。
func isCommand(name string) bool {
	switch name {
	case "check", "sync", "describe", "get", "list", "set", "unset", "attach", "detach":
		return true
	}
	return false
}

// commandUsage 保存每个命令的详细用法；命令级 --help 使用它而不是全局帮助。
var commandUsage = map[string]string{
	"check": `facts check — 检查事实一致性（只读，不修改任何文件）

用法:
  facts check [选项]

选项:
  --json              输出单行机器可读 JSON
  --hook              输出 hook 决策 JSON（一致时为空）
  --paths <p>...      只检查指定文件或目录前缀（可重复；按路径段匹配）
  --fact <k>...       只检查指定事实 key（可重复）

退出码:
  0 全部一致；1 存在 drift；2 存在 blocked 或配置/参数/环境错误
`,
	"sync": `facts sync — 修复 drift（写目标文件；存在 blocked 时整体拒绝写入）

用法:
  facts sync [选项]

选项:
  --json              输出 JSON（含 before/written/after）
  --dry-run           只报告将写入的内容，不落盘
  --require-clean     基于 git HEAD 阻止覆盖手改过的受管值
  --paths <p>...      只处理指定文件或目录前缀（可重复）
  --fact <k>...       只处理指定事实 key（可重复）

说明:
  写入前做 TOCTOU 哈希复核；全部临时文件就绪后才统一 rename；写入后自动复核。
  退出码反映“写入前”的状态：修复了 drift 仍为 1，干净为 0，blocked 为 2。
  进程被强杀/断电不保证自动恢复（无持久化事务日志）。
`,
	"get": `facts get — 查询一个事实及其文件状态（只读）

用法:
  facts get <fact-key> [选项]

选项:
  --json              输出 JSON

说明:
  查询成功但事实存在 drift/blocked 时仍退出 0；事实不存在返回 E_NOT_FOUND。
`,
	"list": `facts list — 列出事实或受管文件（只读）

用法:
  facts list [选项]

选项:
  --files             列出 Target（文件、格式、locator），而不是事实
  --json              输出 JSON

排序确定：事实按 key、Target 按 (file, fact, locator)。
`,
	"set": `facts set — 新增或更新权威事实（只写事实文件）

用法:
  facts set <fact-key>=<value> [选项]

选项:
  --type string|number|boolean   显式指定值类型（默认按字面量推断）
  --dry-run                      显示 diff，不写事实文件
  --json                         输出 JSON

说明:
  只改事实文件，不自动修复目标文件；需要随后运行 facts sync。
`,
	"unset": `facts unset — 删除权威事实（只写事实文件）

用法:
  facts unset <fact-key> [选项]

选项:
  --cascade           同时删除引用该事实的 Target 登记
  --dry-run           显示 diff，不写事实文件
  --json              输出 JSON

仍有 Target 引用且未给 --cascade 时返回 E_IN_USE；不删除目标文件内容。
`,
	"attach": `facts attach — 登记 Facts 与文件位置的对应关系

用法:
  facts attach <file> --fact <key> [选项]

选项:
  --format json|json5|inline|pattern|auto   默认 auto
                       .json→json；.json5/.jsonc→json5；文本/代码扩展名→inline
  --path <path>       json/json5 必需（结构路径）
  --pattern <tpl>     pattern 必需（恰好一个 *，≤256 字符）
  --replace           覆盖同文件同 locator 的既有登记
  --append            仅 inline：定位不到时在文件末尾追加注释包裹的 inline 标记
  --sync              登记后立即修复本次 Slot（写目标文件）
  --dry-run           只显示变更，不写文件
  --json              输出 JSON

说明:
  默认只登记并预检，不写目标文件；--append/--sync 是显式写入行为。
`,
	"detach": `facts detach — 移除文件位置的登记（只写事实文件）

用法:
  facts detach <file> [选项]

选项:
  --fact <key>        只移除该事实的登记；省略则移除该文件的全部登记
  --dry-run           只显示变更，不写文件
  --json              输出 JSON

说明:
  只删除登记，不修改/回滚目标文件内容。
`,
	"describe": `facts describe — 输出工具能力与约束（只读，不需要事实文件）

用法:
  facts describe [--json]

输出:
  命令清单、支持格式、状态/错误码、配置文件发现规则、限制、平台行为等。
  这是 Agent 启动时一次性获取能力的机器可读入口。
`,
}

// printCommandUsage 输出指定命令的详细帮助；未知命令回退到全局帮助。
func printCommandUsage(out io.Writer, command string) {
	if text, ok := commandUsage[command]; ok {
		_, _ = fmt.Fprint(out, text)
		return
	}
	printUsage(out)
}

// hasArg 报告参数列表中是否存在指定 token。
func hasArg(args []string, tokens ...string) bool {
	for _, a := range args {
		for _, t := range tokens {
			if a == t {
				return true
			}
		}
	}
	return false
}
