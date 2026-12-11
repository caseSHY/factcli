// 本文件实现文件登记/注销命令 attach 与 detach。
package cli

import (
	"bytes"
	"facts/internal/check"
	"facts/internal/config"
	"facts/internal/errs"
	"facts/internal/locate"
	"facts/internal/model"
	"facts/internal/report"
	"facts/internal/write"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// sameLocation 报告两个目标是否指向同一文件中的同一位置。
func sameLocation(a, b model.Target) bool {
	return a.File == b.File && a.SortLocator() == b.SortLocator()
}

// inferFormat 按扩展名推断定位格式；无法推断时提示改用 --format/--pattern。
func inferFormat(file string) (string, error) {
	switch strings.ToLower(path.Ext(file)) {
	case ".json":
		return model.FormatJSON, nil
	case ".json5", ".jsonc":
		return model.FormatJSON5, nil
	}
	if locate.SupportsMarker(file) {
		// 0.0.8.a 起文本类文件默认使用更易读的 inline 标记；
		// 需要旧注释标记时显式 --format marker。
		return model.FormatInline, nil
	}
	return "", errs.New(errs.EFormat, "无法推断 %s 的格式；请给 --format 或 --pattern", file)
}

// attachArgError 校验 attach 参数与 format 的组合是否自洽。
func attachArgError(t model.Target, appendMarker bool) error {
	switch t.Format {
	case model.FormatJSON, model.FormatJSON5:
		if t.Path == "" {
			return errs.New(errs.EArgs, "json/json5 目标必须给 --path")
		}
		if t.Pattern != "" || t.MarkerSet {
			return errs.New(errs.EArgs, "json/json5 目标不能带 --pattern / --marker")
		}
	case model.FormatMarker:
		if t.Path != "" || t.Pattern != "" {
			return errs.New(errs.EArgs, "marker 目标不能带 --path / --pattern")
		}
	case model.FormatPattern:
		if t.Pattern == "" {
			return errs.New(errs.EArgs, "pattern 目标必须给 --pattern")
		}
		if t.Path != "" || t.MarkerSet {
			return errs.New(errs.EArgs, "pattern 目标不能带 --path / --marker")
		}
	case model.FormatInline:
		if t.Path != "" || t.Pattern != "" || t.MarkerSet {
			return errs.New(errs.EArgs, "inline 目标不能带 --path / --pattern / --marker")
		}
	default:
		return errs.New(errs.EArgs, "未知 --format %q", t.Format)
	}
	if appendMarker && t.Format != model.FormatMarker && t.Format != model.FormatInline {
		return errs.New(errs.EArgs, "--append 仅适用于 marker / inline 目标")
	}
	return nil
}

// attachHint 返回登记后仍 blocked 时的操作提示。
func attachHint(t model.Target) string {
	if t.Format == model.FormatMarker {
		return "使用 --append 在文末补标记，或手工添加 [" + t.MarkerName() + "] 标记"
	}
	return "检查 --path / --pattern 是否与文件内容匹配"
}

// appendTargetLine 在目标文件末尾追加一行标记（marker 或 inline），必要时先补换行，原子写回。
func appendTargetLine(root string, t model.Target, v model.Value) error {
	abs := filepath.Join(root, filepath.FromSlash(t.File))
	content, err := os.ReadFile(abs)
	if err != nil {
		return errs.New(errs.EIO, "读取 %s 失败: %v", t.File, err)
	}
	var line []byte
	if t.Format == model.FormatInline {
		line, err = locate.AppendInlineLine(t.File, t.Fact, v.RawLiteral())
	} else {
		line, err = locate.AppendMarkerLine(t.File, t.MarkerName(), v.RawLiteral())
	}
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.Write(content)
	// 原文件末尾没有换行时先补一个，避免把新标记拼到上一行内容后面。
	if len(content) > 0 && content[len(content)-1] != '\n' {
		buf.WriteByte('\n')
	}
	buf.Write(line)
	buf.WriteByte('\n')
	if err := write.WriteFileAtomic(abs, buf.Bytes(), write.ModeOf(abs)); err != nil {
		return errs.New(errs.EIO, "写入 %s 失败: %v", t.File, err)
	}
	return nil
}

// runAttach 实现 attach 命令：登记一个位置，可选补 marker 并立即修复该槽位。
func runAttach(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("attach")
	jsonOut := fs.Bool("json", false, "JSON output")
	fact := fs.String("fact", "", "fact key")
	formatFlag := fs.String("format", "auto", "json | json5 | inline | marker | pattern | auto")
	pathFlag := fs.String("path", "", "JSON path")
	patternFlag := fs.String("pattern", "", "single-wildcard template")
	markerFlag := fs.String("marker", "", "marker name")
	replace := fs.Bool("replace", false, "replace an existing registration")
	appendTarget := fs.Bool("append", false, "append a marker/inline token when missing")
	afterSync := fs.Bool("sync", false, "repair this slot after registration")
	dryRun := fs.Bool("dry-run", false, "report without writing")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true, "replace": true, "append": true, "sync": true, "dry-run": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 1 {
		return fail(stderr, errs.New(errs.EArgs, "attach 需要一个文件参数"))
	}
	if *fact == "" {
		return fail(stderr, errs.New(errs.EArgs, "attach 必须给 --fact"))
	}
	file := path.Clean(filepath.ToSlash(positionals[0]))
	root, cfgFile, cfg, release, err := lockRepoConfig(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	defer release()
	value, ok := cfg.Facts[*fact]
	if !ok {
		return fail(stderr, errs.New(errs.ENotFound, "事实 %q 不存在", *fact))
	}
	format := *formatFlag
	if format == "auto" {
		if format, err = inferFormat(file); err != nil {
			return fail(stderr, err)
		}
	}
	t := model.Target{Fact: *fact, File: file, Format: format, Path: *pathFlag, Pattern: *patternFlag, Marker: *markerFlag, MarkerSet: *markerFlag != ""}
	if err := attachArgError(t, *appendTarget); err != nil {
		return fail(stderr, err)
	}
	if err := config.ValidateTarget(cfg, t); err != nil {
		return fail(stderr, errs.New(errs.EConfig, "%v", err))
	}
	// 同一文件 + 同一 locator 视为已登记；覆盖必须显式给 --replace。
	dup := -1
	for i, existing := range cfg.Targets {
		if sameLocation(existing, t) {
			dup = i
			break
		}
	}
	next := cfg.Clone()
	if dup >= 0 {
		if !*replace {
			return fail(stderr, errs.New(errs.EDuplicate, "%s#%s 已登记，使用 --replace 覆盖", t.File, t.Locator()))
		}
		next.Targets[dup] = t
	} else {
		next.Targets = append(next.Targets, t)
	}
	res, err := check.RunTargets(root, cfg, []model.Target{t}, check.Options{})
	if err != nil {
		return fail(stderr, err)
	}
	slot := res.Slots[0]
	// --append：仅在目标缺失时于文末补一行标记，然后重新求值确认。
	if *appendTarget && !*dryRun && slot.State == model.StateBlocked && slot.Code == errs.BlockMissing {
		if err := appendTargetLine(root, t, value); err != nil {
			return fail(stderr, err)
		}
		if res, err = check.RunTargets(root, cfg, []model.Target{t}, check.Options{}); err != nil {
			return fail(stderr, err)
		}
		slot = res.Slots[0]
	}
	changed, diff, err := saveConfig(cfgFile, next, *dryRun)
	if err != nil {
		return fail(stderr, err)
	}
	// --sync：登记成功后立即修复该槽位的 drift。
	if *afterSync && !*dryRun && slot.State == model.StateDrift {
		if err := applySync(root, res); err != nil {
			return fail(stderr, err)
		}
		if res, err = check.RunTargets(root, cfg, []model.Target{t}, check.Options{}); err != nil {
			return fail(stderr, err)
		}
		slot = res.Slots[0]
	}
	if *jsonOut {
		info := &report.SlotInfo{ID: slot.ID(), Fact: slot.Target.Fact, State: string(slot.State)}
		if slot.State == model.StateDrift {
			info.To = slot.To
		}
		report.MaintenanceJSON(stdout, version, "attach", changed, "", nil, info, nil, diff)
	} else if *dryRun {
		printDiff(stdout, diff)
	} else {
		fmt.Fprintf(stdout, "attached %s  %s\n", slot.ID(), stateLabel(slot))
		if slot.State == model.StateBlocked {
			fmt.Fprintf(stdout, "hint  %s\n", attachHint(t))
		}
	}
	// 显式请求 --append / --sync 后仍未恢复正常，属于命令失败，不能静默返回 0。
	if (*appendTarget || *afterSync) && !*dryRun && slot.State != model.StateOK {
		return fail(stderr, errs.New(errs.EIO, "%s#%s 追加/同步后仍未恢复正常（%s）",
			slot.Target.File, slot.Target.Locator(), stateLabel(slot)))
	}
	return 0
}

// runDetach 实现 detach 命令：按文件（可选限定 fact）移除登记项。
func runDetach(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("detach")
	jsonOut := fs.Bool("json", false, "JSON output")
	dryRun := fs.Bool("dry-run", false, "report without writing")
	fact := fs.String("fact", "", "only detach this fact")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true, "dry-run": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 1 {
		return fail(stderr, errs.New(errs.EArgs, "detach 需要一个文件参数"))
	}
	file := path.Clean(filepath.ToSlash(positionals[0]))
	_, cfgFile, cfg, release, err := lockRepoConfig(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	defer release()
	next := cfg.Clone()
	removed := 0
	// 原地过滤复用克隆后的切片，未命中的登记项保持原顺序。
	kept := next.Targets[:0]
	for _, t := range next.Targets {
		if t.File == file && (*fact == "" || t.Fact == *fact) {
			removed++
			continue
		}
		kept = append(kept, t)
	}
	next.Targets = kept
	changed, diff, err := saveConfig(cfgFile, next, *dryRun)
	if err != nil {
		return fail(stderr, err)
	}
	if *jsonOut {
		report.MaintenanceJSON(stdout, version, "detach", changed, "", nil, nil, &removed, diff)
	} else if *dryRun {
		printDiff(stdout, diff)
	} else if removed > 0 {
		fmt.Fprintf(stdout, "detached %d %s\n", removed, plural(removed, "target", "targets"))
	}
	return 0
}
