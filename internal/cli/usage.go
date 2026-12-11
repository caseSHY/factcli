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
                  [--marker ...] [--replace] [--append] [--sync] [--dry-run] [--json]
  detach  <file> [--fact <key>] [--dry-run] [--json]
  describe [--json]

退出码:
  0  全部一致
  1  存在 drift（运行 facts sync 修复）
  2  存在 blocked，或配置/参数/环境错误（停止并交人处理）

文档: https://github.com/caseSHY/factcli/blob/main/README.md
`

// printUsage 输出用法说明。
func printUsage(out io.Writer) {
	_, _ = fmt.Fprint(out, usageText)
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
