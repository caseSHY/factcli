// Package cli 实现命令行入口、参数解析、命令分派与退出码约定。
//
// 只读命令（check/get/list/describe）不加锁；维护命令（set/unset/attach/detach）
// 在“读-改-写”配置期间持有进程锁；sync 通过两阶段提交写目标文件。
package cli

import (
	"flag"
	"fmt"
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/report"
	"io"
	"strings"
)

// Run 执行 CLI：args 不含程序名，返回进程退出码。
func Run(args []string, version string, stdout, stderr io.Writer) int {
	cfgPath, rest, err := extractConfig(args)
	if err != nil {
		return fail(stderr, err)
	}
	// 版本号优先于帮助；命令级 --help 输出该命令的完整参数说明。
	if hasArg(args, "--version", "-V") {
		fmt.Fprintf(stdout, "facts %s\n", version)
		return 0
	}
	if len(rest) > 0 && isCommand(rest[0]) && hasArg(rest[1:], "--help", "-h") {
		printCommandUsage(stdout, rest[0])
		return 0
	}
	if hasArg(args, "--help", "-h") {
		printUsage(stdout)
		return 0
	}
	if len(rest) == 0 {
		return fail(stderr, errs.New(errs.EArgs, "缺少命令；使用 facts --help 查看用法"))
	}
	switch rest[0] {
	case "check":
		return runCheck(rest[1:], cfgPath, version, stdout, stderr)
	case "sync":
		return runSync(rest[1:], cfgPath, version, stdout, stderr)
	case "describe":
		return runDescribe(rest[1:], version, stdout, stderr)
	case "get":
		return runGet(rest[1:], cfgPath, version, stdout, stderr)
	case "list":
		return runList(rest[1:], cfgPath, version, stdout, stderr)
	case "set":
		return runSet(rest[1:], cfgPath, version, stdout, stderr)
	case "unset":
		return runUnset(rest[1:], cfgPath, version, stdout, stderr)
	case "attach":
		return runAttach(rest[1:], cfgPath, version, stdout, stderr)
	case "detach":
		return runDetach(rest[1:], cfgPath, version, stdout, stderr)
	default:
		return fail(stderr, errs.New(errs.EArgs, "未知命令 %q；使用 facts --help 查看用法", rest[0]))
	}
}

// extractConfig 从 args 中移除 --config（含 --config=value 形式），
// 无论它出现在命令前还是命令后；其余参数保持原顺序。
func extractConfig(args []string) (string, []string, error) {
	var path string
	rest := make([]string, 0, len(args))
	set := func(value string) error {
		// 重复给 --config 视为参数错误，避免“最后一个生效”的歧义。
		if path != "" {
			return errs.New(errs.EArgs, "--config 只能给一次")
		}
		if value == "" {
			return errs.New(errs.EArgs, "--config 缺少文件路径")
		}
		path = value
		return nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--config":
			if i+1 >= len(args) {
				return "", nil, errs.New(errs.EArgs, "--config 缺少文件路径")
			}
			i++
			if err := set(args[i]); err != nil {
				return "", nil, err
			}
		case strings.HasPrefix(a, "--config="):
			if err := set(strings.TrimPrefix(a, "--config=")); err != nil {
				return "", nil, err
			}
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, nil
}

// fail 输出统一错误行并返回退出码 2（配置/参数/环境错误）。
func fail(w io.Writer, err error) int {
	fmt.Fprintf(w, "error  %s  %s\n", errs.CodeOf(err), err)
	return 2
}

// multiFlag 是可重复出现的字符串 flag，用于 --paths / --fact。
type multiFlag []string

// String 返回逗号连接的多值 flag，满足 flag.Value 接口。
func (m *multiFlag) String() string { return strings.Join(*m, ",") }

// Set 追加一个 flag 值，满足 flag.Value 接口。
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// newFlagSet 创建不打印用法的 FlagSet：错误统一由本包渲染。
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// noPositional 校验命令不接受位置参数。
func noPositional(fs *flag.FlagSet, command string) error {
	if fs.NArg() > 0 {
		return errs.New(errs.EArgs, "%s 不接受位置参数: %s", command, strings.Join(fs.Args(), " "))
	}
	return nil
}

// parseFlags 解析 flag，并把 flag 包的报错包装为 E_ARGS。
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return errs.New(errs.EArgs, "%v", err)
	}
	return nil
}

// parseInterspersed 允许 flag 与位置参数任意顺序混排。
//
// boolFlags 标记不接收值的开关；其余以 '-' 开头的 token 会把下一个参数
// 当作自己的值一起收集，最后交给 flag 包统一解析与报错。
func parseInterspersed(fs *flag.FlagSet, args []string, boolFlags map[string]bool) ([]string, error) {
	var positionals, flags []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			positionals = append(positionals, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") || boolFlags[name] {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	if err := fs.Parse(flags); err != nil {
		return nil, errs.New(errs.EArgs, "%v", err)
	}
	return positionals, nil
}

// runDescribe 实现 describe 命令；不读取事实文件，只输出能力描述。
func runDescribe(args []string, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("describe")
	jsonOut := fs.Bool("json", false, "JSON output")
	if err := parseFlags(fs, args); err != nil {
		return fail(stderr, err)
	}
	if err := noPositional(fs, "describe"); err != nil {
		return fail(stderr, err)
	}
	info := report.ConfigInfo{Flag: "--config", Default: config.DefaultName, Candidates: append([]string(nil), config.CandidateNames...)}
	if *jsonOut {
		report.DescribeJSON(stdout, version, info)
	} else {
		report.DescribeText(stdout, version, info)
	}
	return 0
}
