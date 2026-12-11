package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"facts/internal/check"
	"facts/internal/config"
	"facts/internal/errs"
	"facts/internal/locate"
	"facts/internal/model"
	"facts/internal/report"
	"facts/internal/write"
)

// saveConfig 在 dry-run 时只渲染 diff，否则原子写回配置并报告是否变化。
func saveConfig(root string, next *config.Config, dryRun bool) (changed bool, diff string, err error) {
	if dryRun {
		diff, err = config.Diff(root, next)
		return false, diff, err
	}
	changed, err = config.SaveFile(root, next)
	return changed, "", err
}

// printDiff 输出 diff；没有变化时输出 no changes。
func printDiff(w io.Writer, diff string) {
	if strings.TrimSpace(diff) == "" {
		fmt.Fprintln(w, "no changes")
		return
	}
	fmt.Fprint(w, diff)
}

// sortedTargets 返回按 (file, fact, locator) 排序的目标副本。
func sortedTargets(cfg *config.Config) []model.Target {
	out := append([]model.Target(nil), cfg.Targets...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Fact != b.Fact {
			return a.Fact < b.Fact
		}
		return a.SortLocator() < b.SortLocator()
	})
	return out
}

// targetsForFact 返回引用指定事实的全部目标（保持配置中的原始顺序）。
func targetsForFact(cfg *config.Config, fact string) []model.Target {
	var out []model.Target
	for _, t := range cfg.Targets {
		if t.Fact == fact {
			out = append(out, t)
		}
	}
	return out
}

// stateLabel 返回槽位的展示标签：blocked 显示原因码，其余显示状态。
func stateLabel(slot model.Slot) string {
	if slot.State == model.StateBlocked {
		return slot.Code
	}
	return string(slot.State)
}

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

// buildValue 按 --type 把命令行文本转换为事实值。
func buildValue(raw, typ string) (model.Value, error) {
	switch typ {
	case "string":
		return model.String(raw), nil
	case "number":
		n, err := config.FormatNumberLiteral(raw)
		if err != nil {
			return model.Value{}, errs.New(errs.EArgs, "%v", err)
		}
		return model.Number(n), nil
	case "boolean":
		b, err := config.ParseBoolLiteral(raw)
		if err != nil {
			return model.Value{}, errs.New(errs.EArgs, "%v", err)
		}
		return model.Boolean(b), nil
	}
	return model.Value{}, errs.New(errs.EArgs, "--type 必须是 string / number / boolean")
}

// runSet 实现 set 命令：加锁后克隆配置、写入事实并原子保存。
func runSet(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("set")
	jsonOut := fs.Bool("json", false, "JSON output")
	dryRun := fs.Bool("dry-run", false, "report without writing")
	typ := fs.String("type", "string", "string | number | boolean")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true, "dry-run": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 1 {
		return fail(stderr, errs.New(errs.EArgs, "set 需要一个 key=value 参数"))
	}
	key, raw, found := strings.Cut(positionals[0], "=")
	if !found {
		return fail(stderr, errs.New(errs.EArgs, "参数必须是 key=value"))
	}
	if err := config.ValidateKey(key); err != nil {
		return fail(stderr, errs.New(errs.EConfig, "%v", err))
	}
	value, err := buildValue(raw, *typ)
	if err != nil {
		return fail(stderr, err)
	}
	if err := config.ValidateValue(value); err != nil {
		return fail(stderr, errs.New(errs.EConfig, "%v", err))
	}
	_, cfgFile, cfg, release, err := lockRepoConfig(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	defer release()
	// 先改克隆出的副本，保存成功后才影响磁盘上的配置。
	next := cfg.Clone()
	next.Facts[key] = value
	changed, diff, err := saveConfig(cfgFile, next, *dryRun)
	if err != nil {
		return fail(stderr, err)
	}
	if *jsonOut {
		report.MaintenanceJSON(stdout, version, "set", changed, key, report.ValueOut(value), nil, nil, diff)
	} else if *dryRun {
		printDiff(stdout, diff)
	} else {
		fmt.Fprintf(stdout, "%s = %s\n", key, value.Literal())
	}
	return 0
}

// runUnset 实现 unset 命令：删除事实；仍被引用时要求 --cascade。
func runUnset(args []string, cfgPath, version string, stdout, stderr io.Writer) int {
	fs := newFlagSet("unset")
	jsonOut := fs.Bool("json", false, "JSON output")
	dryRun := fs.Bool("dry-run", false, "report without writing")
	cascade := fs.Bool("cascade", false, "remove referencing targets too")
	positionals, err := parseInterspersed(fs, args, map[string]bool{"json": true, "dry-run": true, "cascade": true})
	if err != nil {
		return fail(stderr, err)
	}
	if len(positionals) != 1 {
		return fail(stderr, errs.New(errs.EArgs, "unset 需要一个事实 key"))
	}
	key := positionals[0]
	if err := config.ValidateKey(key); err != nil {
		return fail(stderr, errs.New(errs.EConfig, "%v", err))
	}
	_, cfgFile, cfg, release, err := lockRepoConfig(cfgPath)
	if err != nil {
		return fail(stderr, err)
	}
	defer release()
	next := cfg.Clone()
	removed := 0
	if _, ok := next.Facts[key]; ok {
		refs := 0
		for _, t := range next.Targets {
			if t.Fact == key {
				refs++
			}
		}
		if refs > 0 && !*cascade {
			// 仍被目标引用时默认拒绝删除，避免配置中出现悬挂引用。
			return fail(stderr, errs.New(errs.EInUse, "事实 %q 仍被 %d 个目标引用，使用 --cascade 一并删除", key, refs))
		}
		delete(next.Facts, key)
		if *cascade {
			kept := next.Targets[:0]
			for _, t := range next.Targets {
				if t.Fact == key {
					removed++
					continue
				}
				kept = append(kept, t)
			}
			next.Targets = kept
		}
	}
	changed, diff, err := saveConfig(cfgFile, next, *dryRun)
	if err != nil {
		return fail(stderr, err)
	}
	if *jsonOut {
		var removedPtr *int
		if *cascade {
			removedPtr = &removed
		}
		report.MaintenanceJSON(stdout, version, "unset", changed, key, nil, nil, removedPtr, diff)
	} else if *dryRun {
		printDiff(stdout, diff)
	} else if changed {
		fmt.Fprintf(stdout, "unset %s\n", key)
	}
	return 0
}

// plural 按数量选择单数/复数文案。
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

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
		return model.FormatMarker, nil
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
	default:
		return errs.New(errs.EArgs, "未知 --format %q", t.Format)
	}
	if appendMarker && t.Format != model.FormatMarker {
		return errs.New(errs.EArgs, "--append 仅适用于 marker 目标")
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

// appendMarkerLine 在目标文件末尾追加一行 marker（必要时先补换行），原子写回。
func appendMarkerLine(root string, t model.Target, v model.Value) error {
	abs := filepath.Join(root, filepath.FromSlash(t.File))
	content, err := os.ReadFile(abs)
	if err != nil {
		return errs.New(errs.EIO, "读取 %s 失败: %v", t.File, err)
	}
	line, err := locate.AppendMarkerLine(t.File, t.MarkerName(), v.RawLiteral())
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
	formatFlag := fs.String("format", "auto", "json | json5 | marker | pattern | auto")
	pathFlag := fs.String("path", "", "JSON path")
	patternFlag := fs.String("pattern", "", "single-wildcard template")
	markerFlag := fs.String("marker", "", "marker name")
	replace := fs.Bool("replace", false, "replace an existing registration")
	appendMarker := fs.Bool("append", false, "append a marker when missing")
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
	if err := attachArgError(t, *appendMarker); err != nil {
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
	if *appendMarker && !*dryRun && slot.State == model.StateBlocked && slot.Code == errs.BlockMissing {
		if err := appendMarkerLine(root, t, value); err != nil {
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
	if (*appendMarker || *afterSync) && !*dryRun && slot.State != model.StateOK {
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
