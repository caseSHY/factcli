// 本文件实现只读查询命令 get 与 list。
package cli

import (
	"github.com/caseSHY/factcli/internal/check"
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/report"
	"io"
	"sort"
)

// runGet 实现 get 命令：查询事实值及其全部副本的状态。
func runGet(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("get")
	jsonOut := fs.Bool("json", false, "JSON output")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 1 {
		return fail(stderr, errs.New(errs.EArgs, "get 需要一个事实 key"))
	}
	key := positionals[0]
	if err := config.ValidateKey(key); err != nil {
		return fail(stderr, errs.New(errs.EConfig, "%v", err))
	}
	root, _, cfg, err := loadRepo(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	value, ok := cfg.Facts[key]
	if !ok {
		return fail(stderr, errs.New(errs.ENotFound, "事实 %q 不存在", key))
	}
	res, err := check.RunTargets(root, cfg, targetsForFact(cfg, key), check.Options{})
	if err != nil {
		return fail(stderr, err)
	}
	rows := make([]report.GetRow, 0, len(res.Slots))
	for _, s := range res.Slots {
		rows = append(rows, report.GetRow{
			ID: s.ID(), File: s.Target.File, Format: s.Target.Format, Locator: s.Target.Locator(),
			State: string(s.State), Code: s.Code, From: s.From,
		})
	}
	if *jsonOut {
		report.GetJSON(stdout, version, key, value, rows)
	} else {
		report.GetText(stdout, key, value, rows)
	}
	return 0
}

// runList 实现 list 命令：默认列出事实，--files 列出受管位置。
func runList(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("list")
	jsonOut := fs.Bool("json", false, "JSON output")
	filesMode := fs.Bool("files", false, "list managed files")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true, "files": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 0 {
		return fail(stderr, errs.New(errs.EArgs, "list 不接受位置参数"))
	}
	_, _, cfg, err := loadRepo(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	if *filesMode {
		rows := make([]report.ListFileRow, 0, len(cfg.Targets))
		for _, t := range sortedTargets(cfg) {
			rows = append(rows, report.ListFileRow{File: t.File, Format: t.Format, Locator: t.FileLocator(), Fact: t.Fact})
		}
		if *jsonOut {
			report.ListJSON(stdout, version, nil, rows)
		} else {
			report.ListFilesText(stdout, rows)
		}
		return 0
	}
	counts := map[string]int{}
	for _, t := range cfg.Targets {
		counts[t.Fact]++
	}
	keys := make([]string, 0, len(cfg.Facts))
	for k := range cfg.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([]report.ListFactRow, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, report.ListFactRow{Key: k, Value: cfg.Facts[k], Files: counts[k]})
	}
	if *jsonOut {
		report.ListJSON(stdout, version, rows, nil)
	} else {
		report.ListFactsText(stdout, rows)
	}
	return 0
}
