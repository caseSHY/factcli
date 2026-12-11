// Package cli implements the command line interface, flags, and exit codes.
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

	"facts/internal/check"
	"facts/internal/config"
	"facts/internal/errs"
	"facts/internal/model"
	"facts/internal/report"
	"facts/internal/vcs"
	"facts/internal/write"
)

// Run executes the CLI with args (without the program name) and returns the
// process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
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
		return fail(stderr, errs.New(errs.EArgs, "未知命令 %q", rest[0]))
	}
}

// extractConfig removes --config/-c from args, wherever it appears.
func extractConfig(args []string) (string, []string, error) {
	var path string
	rest := make([]string, 0, len(args))
	set := func(value string) error {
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

func fail(w io.Writer, err error) int {
	fmt.Fprintf(w, "error  %s  %s\n", errs.CodeOf(err), err)
	return 2
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func noPositional(fs *flag.FlagSet, command string) error {
	if fs.NArg() > 0 {
		return errs.New(errs.EArgs, "%s 不接受位置参数: %s", command, strings.Join(fs.Args(), " "))
	}
	return nil
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return errs.New(errs.EArgs, "%v", err)
	}
	return nil
}

// parseInterspersed parses flags and positional arguments in any order.
// boolFlags names flags that take no value.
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

// loadRepo resolves the facts file (explicit --config or upward discovery) and
// loads it. The repository root is the facts file's directory.
func loadRepo(cfgPath string) (root, cfgFile string, cfg *config.Config, err error) {
	if cfgPath == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", "", nil, errs.New(errs.EIO, "无法获取当前目录: %v", err)
		}
		found, ok := config.Find(cwd)
		if !ok {
			return "", "", nil, errs.New(errs.EConfig,
				"未找到 facts 配置文件（%s 或 %s）；请在仓库根创建，或用 --config 指定",
				config.CandidateNames[0], config.CandidateNames[1])
		}
		cfgPath = found
	} else {
		abs, err := filepath.Abs(cfgPath)
		if err != nil {
			return "", "", nil, errs.New(errs.EArgs, "--config 路径非法: %v", err)
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			return "", "", nil, errs.New(errs.EConfig, "配置文件 %s 不存在", cfgPath)
		}
		cfgPath = abs
	}
	cfg, err = config.LoadFile(cfgPath)
	if err != nil {
		return "", "", nil, err
	}
	return filepath.Dir(cfgPath), cfgPath, cfg, nil
}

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
	if *requireClean && !vcs.IsRepo(root) {
		return fail(stderr, errs.New(errs.EEnv, "--require-clean 需要 git 仓库"))
	}
	opts.RequireClean = *requireClean
	res, err := check.Run(root, cfg, opts)
	if err != nil {
		return fail(stderr, err)
	}
	_, drift, blocked := res.Counts()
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
	sort.Strings(files)
	for _, rel := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		content, err := os.ReadFile(abs)
		if err != nil {
			return errs.New(errs.EIO, "读取 %s 失败: %v", rel, err)
		}
		if sha256.Sum256(content) != res.Hashes[rel] {
			return errs.New(errs.EIO, "%s 在检查后被修改，已放弃写入", rel)
		}
		var edits []write.Edit
		for _, s := range byFile[rel] {
			for _, sp := range s.Spans {
				edits = append(edits, write.Edit{Start: sp.Start, End: sp.End, Replacement: []byte(s.To)})
			}
		}
		next, err := write.Splice(content, edits)
		if err != nil {
			return errs.New(errs.EIO, "构造 %s 的新内容失败: %v", rel, err)
		}
		if err := write.WriteFileAtomic(abs, next, write.ModeOf(abs)); err != nil {
			return errs.New(errs.EIO, "写入 %s 失败: %v", rel, err)
		}
	}
	return nil
}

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
