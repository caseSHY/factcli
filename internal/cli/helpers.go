// 本文件存放维护命令共用的小工具（配置保存、diff、排序、状态标签等）。
package cli

import (
	"fmt"
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/model"
	"io"
	"sort"
	"strings"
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

// plural 按数量选择单数/复数文案。
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
