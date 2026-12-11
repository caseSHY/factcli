// Package cli 实现命令行入口、参数解析、命令分派与退出码约定。
//
// 只读命令（check/get/list/describe）不加锁；维护命令（set/unset/attach/detach）
// 在“读-改-写”配置期间持有进程锁；sync 通过两阶段提交写目标文件。
package cli

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"facts/internal/check"
	"facts/internal/config"
	"facts/internal/errs"
	"facts/internal/model"
	"facts/internal/report"
	"facts/internal/vcs"
	"facts/internal/write"
)

// Run 执行 CLI：args 不含程序名，返回进程退出码。
func Run(args []string, version string, stdout, stderr io.Writer) int {
	// --help / --version 是全局选项，优先于命令解析。
	if hasArg(args, "--help", "-h") {
		printUsage(stdout)
		return 0
	}
	if hasArg(args, "--version", "-V") {
		fmt.Fprintf(stdout, "facts %s\n", version)
		return 0
	}
	cfgPath, rest, err := extractConfig(args)
	if err != nil {
		return fail(stderr, err)
	}
	if len(rest) == 0 {
		return fail(stderr, errs.New(errs.EArgs, "缺少命令；使用 facts describe 查看能力"))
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

// resolveRepoFile 解析标准事实文件路径（--config 或向上发现），不读取内容。
func resolveRepoFile(cfgPath string) (string, error) {
	if cfgPath == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", errs.New(errs.EIO, "无法获取当前目录: %v", err)
		}
		found, ok := config.Find(cwd)
		if !ok {
			return "", errs.New(errs.EConfig,
				"未找到 facts 配置文件（%s 或 %s）；请在仓库根创建，或用 --config 指定",
				config.CandidateNames[0], config.CandidateNames[1])
		}
		return found, nil
	}
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		return "", errs.New(errs.EArgs, "--config 路径非法: %v", err)
	}
	// 显式 --config 必须是已存在的文件，提前拦下明显的路径错误。
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		return "", errs.New(errs.EConfig, "配置文件 %s 不存在", cfgPath)
	}
	return abs, nil
}

// loadRepo 供只读命令使用：解析事实文件并读取配置。
func loadRepo(cfgPath string) (root, cfgFile string, cfg *config.Config, err error) {
	cfgFile, err = resolveRepoFile(cfgPath)
	if err != nil {
		return "", "", nil, err
	}
	cfg, err = config.LoadFile(cfgFile)
	if err != nil {
		return "", "", nil, err
	}
	return filepath.Dir(cfgFile), cfgFile, cfg, nil
}

// lockRepoConfig 供维护命令使用：解析 → 加进程锁 → 读取配置。
// 返回值中的 release 必须在命令结束时调用，保证读-改-写期间不被并发覆盖。
func lockRepoConfig(cfgPath string) (root, cfgFile string, cfg *config.Config, release func(), err error) {
	cfgFile, err = resolveRepoFile(cfgPath)
	if err != nil {
		return "", "", nil, nil, err
	}
	lock, err := config.Acquire(cfgFile, 10*time.Second)
	if err != nil {
		return "", "", nil, nil, err
	}
	cfg, err = config.LoadFile(cfgFile)
	if err != nil {
		lock.Release()
		return "", "", nil, nil, err
	}
	return filepath.Dir(cfgFile), cfgFile, cfg, lock.Release, nil
}

// runCheck 实现 check 命令：加载配置、求值并按 --hook/--json/文本输出。
func runCheck(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("check")
	jsonOut := fs.Bool("json", false, "JSON output")
	hook := fs.Bool("hook", false, "hook decision output")
	opts := check.Options{}
	var paths, facts multiFlag
	fs.Var(&paths, "paths", "target file path prefixes")
	fs.Var(&facts, "fact", "fact keys")
	if err := parseFlags(fs, args); err != nil {
		return fail(stderr, err)
	}
	if err := noPositional(fs, "check"); err != nil {
		return fail(stderr, err)
	}
	opts.Paths, opts.Facts = paths, facts
	root, _, cfg, err := loadRepo(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := check.Run(root, cfg, opts)
	if err != nil {
		return fail(stderr, err)
	}
	switch {
	case *hook:
		report.HookJSON(stdout, res.Slots)
	case *jsonOut:
		report.CheckJSON(stdout, version, "check", res.Slots)
	default:
		report.CheckText(stdout, res.Slots)
	}
	return res.ExitCode()
}

// runSync 实现 sync 命令：先检查，再在没有 blocked 的前提下修复 drift。
func runSync(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("sync")
	jsonOut := fs.Bool("json", false, "JSON output")
	dryRun := fs.Bool("dry-run", false, "report without writing")
	requireClean := fs.Bool("require-clean", false, "refuse to overwrite manual edits")
	opts := check.Options{}
	var paths, facts multiFlag
	fs.Var(&paths, "paths", "target file path prefixes")
	fs.Var(&facts, "fact", "fact keys")
	if err := parseFlags(fs, args); err != nil {
		return fail(stderr, err)
	}
	if err := noPositional(fs, "sync"); err != nil {
		return fail(stderr, err)
	}
	opts.Paths, opts.Facts = paths, facts
	root, _, cfg, err := loadRepo(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	// --require-clean 依赖 git 基线，没有仓库时直接按环境错误退出。
	if *requireClean && !vcs.IsRepo(root) {
		return fail(stderr, errs.New(errs.EEnv, "--require-clean 需要 git 仓库"))
	}
	opts.RequireClean = *requireClean
	res, err := check.Run(root, cfg, opts)
	if err != nil {
		return fail(stderr, err)
	}
	_, drift, blocked := res.Counts()
	// 存在 blocked 时整批放弃写入：宁可全部不写，也不留下“修了一半”的状态。
	if blocked == 0 && drift > 0 && !*dryRun {
		if err := applySync(root, res); err != nil {
			return fail(stderr, err)
		}
	}
	if *jsonOut {
		report.CheckJSON(stdout, version, "sync", res.Slots)
	} else {
		report.SyncText(stdout, res.Slots, *dryRun)
	}
	return res.ExitCode()
}

// applySync 以两阶段提交方式写入所有 drift 文件：
//  1. 全部文件先写入同目录临时文件并 fsync；
//  2. 全部临时文件就绪后统一 rename。
//
// 任一步失败都不会留下“只改了一部分文件”的状态（见 write.CommitAll 的回滚逻辑）。
func applySync(root string, res *check.Result) error {
	byFile := map[string][]model.Slot{}
	var files []string
	for _, s := range res.Slots {
		if s.State != model.StateDrift {
			continue
		}
		if _, ok := byFile[s.Target.File]; !ok {
			files = append(files, s.Target.File)
		}
		byFile[s.Target.File] = append(byFile[s.Target.File], s)
	}
	// 按文件路径排序，保证两阶段提交顺序确定、失败点可复现。
	sort.Strings(files)

	pending := make([]*write.Pending, 0, len(files))
	fail := func(err error) error {
		write.Discard(pending)
		return err
	}
	for _, rel := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		content, err := os.ReadFile(abs)
		if err != nil {
			return fail(errs.New(errs.EIO, "读取 %s 失败: %v", rel, err))
		}
		// TOCTOU 防护：检查后文件被改则整体放弃，避免覆盖他人的修改。
		if sha256.Sum256(content) != res.Hashes[rel] {
			return fail(errs.New(errs.EIO, "%s 在检查后被修改，已放弃写入", rel))
		}
		var edits []write.Edit
		for _, s := range byFile[rel] {
			for _, sp := range s.Spans {
				edits = append(edits, write.Edit{Start: sp.Start, End: sp.End, Replacement: []byte(s.To)})
			}
		}
		next, err := write.Splice(content, edits)
		if err != nil {
			return fail(errs.New(errs.EIO, "构造 %s 的新内容失败: %v", rel, err))
		}
		p, err := write.PrepareAtomic(abs, next, content, write.ModeOf(abs))
		if err != nil {
			return fail(errs.New(errs.EIO, "准备写入 %s 失败: %v", rel, err))
		}
		pending = append(pending, p)
	}
	if err := write.CommitAll(pending); err != nil {
		return errs.New(errs.EIO, "提交写入失败: %v", err)
	}
	return nil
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
