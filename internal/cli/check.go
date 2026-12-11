// 本文件实现只读判定命令 check 与安全修复命令 sync。
package cli

import (
	"crypto/sha256"
	"github.com/caseSHY/factcli/internal/check"
	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/model"
	"github.com/caseSHY/factcli/internal/report"
	"github.com/caseSHY/factcli/internal/vcs"
	"github.com/caseSHY/factcli/internal/write"
	"io"
	"os"
	"path/filepath"
	"sort"
)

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
	beforeOK, drift, blocked := res.Counts()
	afterOK, afterDrift, afterBlocked := beforeOK, drift, blocked
	writtenFiles, writtenSlots := 0, 0
	commandOK := blocked == 0
	// 存在 blocked 时整批放弃写入：宁可全部不写，也不留下“修了一半”的状态。
	if blocked == 0 && drift > 0 && !*dryRun {
		if err := applySync(root, res); err != nil {
			return fail(stderr, err)
		}
		writtenFiles, writtenSlots = countDrift(res)
		// 写入后立即复核：sync 成功返回即代表受管位置已经一致，调用方无需再跑 check。
		verify, err := check.Run(root, cfg, opts)
		if err != nil {
			return fail(stderr, err)
		}
		afterOK, afterDrift, afterBlocked = verify.Counts()
		if afterDrift > 0 || afterBlocked > 0 {
			commandOK = false
			return fail(stderr, errs.New(errs.EIO,
				"写入后复核失败：仍有 %d drift / %d blocked，请人工检查", afterDrift, afterBlocked))
		}
	}
	if *jsonOut {
		report.SyncJSON(stdout, version, res.Slots,
			beforeOK, drift, blocked, writtenFiles, writtenSlots,
			afterOK, afterDrift, afterBlocked, commandOK)
	} else {
		report.SyncText(stdout, res.Slots, *dryRun)
	}
	return res.ExitCode()
}

// countDrift 统计 drift 槽位数量与涉及文件数（用于 sync 的 written 字段）。
func countDrift(res *check.Result) (files, slots int) {
	seen := map[string]bool{}
	for _, s := range res.Slots {
		if s.State != model.StateDrift {
			continue
		}
		slots++
		seen[s.Target.File] = true
	}
	return len(seen), slots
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
