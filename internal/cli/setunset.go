// 本文件实现事实增删命令 set 与 unset。
package cli

import (
	"fmt"
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/model"
	"github.com/caseSHY/factcli/internal/report"
	"io"
	"strings"
)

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
