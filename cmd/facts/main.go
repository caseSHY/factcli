// Command facts 是确定性事实同步命令行工具。
//
// 它把仓库中的权威事实同步到受管文件中的各个副本；本包只负责进程入口，
// 具体命令、参数与退出码由 internal/cli 实现。
package main

import (
	"os"

	"github.com/caseSHY/factcli/internal/cli"
	buildversion "github.com/caseSHY/factcli/internal/version"
)

// version 是二进制内嵌版本号。发布构建通过
// -ldflags "-X main.version=<tag 版本>" 注入；
// 默认值来自 internal/version 这一唯一版本源。
var version = buildversion.Version

func main() {
	// 退出码约定：0 全部一致，1 存在 drift，2 存在 blocked 或配置/参数/环境错误。
	os.Exit(cli.Run(os.Args[1:], version, os.Stdout, os.Stderr))
}
