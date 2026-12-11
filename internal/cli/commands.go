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
	if len(args) == 0 {
		return fail(stderr, errs.New(errs.EArgs, "缺少命令；使用 facts describe 查看能力"))
	}
	switch args[0] {
	case "check":
		return runCheck(args[1:], version, stdout, stderr)
	case "sync":
		return runSync(args[1:], version, stdout, stderr)
	case "describe":
		return runDescribe(args[1:], version, stdout, stderr)
	case "get":
		return runGet(args[1:], version, stdout, stderr)
	case "list":
		return runList(args[1:], version, stdout, stderr)
	case "set":
		return runSet(args[1:], version, stdout, stderr)
	case "unset":
		return runUnset(args[1:], version, stdout, stderr)
	case "attach":
		return runAttach(args[1:], version, stdout, stderr)
	case "detach":
		return runDetach(args[1:], version, stdout, stderr)
	default:
		return fail(stderr, errs.New(errs.EArgs, "未知命令 %q", args[0]))
	}
}

func fail(w io.Writer, err error) int {
	fmt.Fprintf(w, "error  %s  %s\n", errs.CodeOf(err), err)
	return 2
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", errs.New(errs.EIO, "无法获取当前目录: %v", err)
	}
	for {
		if st, err := os.Stat(config.Path(dir)); err == nil && !st.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errs.New(errs.EConfig, "未找到 facts.json，请在仓库内运行")
		}
		dir = parent
	}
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

func loadRepo() (string, *config.Config, error) {
	root, err := findRoot()
	if err != nil {
		return "", nil, err
	}
	cfg, err := config.Load(root)
	if err != nil {
		return "", nil, err
	}
	return root, cfg, nil
}

func runCheck(args []string, version string, stdout, stderr io.Writer) int {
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
	root, cfg, err := loadRepo()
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

func runSync(args []string, version string, stdout, stderr io.Writer) int {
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
	root, cfg, err := loadRepo()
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
	if *jsonOut {
		report.DescribeJSON(stdout, version)
	} else {
		report.DescribeText(stdout, version)
	}
	return 0
}
