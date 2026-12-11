package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/caseSHY/factcli/internal/model"
)

// slotCount 渲染槽位数量短语（处理单复数）。
func slotCount(n int, suffix string) string {
	if n == 1 {
		return "1 slot " + suffix
	}
	return fmt.Sprintf("%d slots %s", n, suffix)
}

// fileCount 渲染文件数量短语（处理单复数）。
func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// countsText 把各状态数量渲染为 "N ok, N drift, N blocked" 形式。
func countsText(ok, drift, blocked int) string {
	var parts []string
	if ok > 0 {
		parts = append(parts, fmt.Sprintf("%d ok", ok))
	}
	if drift > 0 {
		parts = append(parts, fmt.Sprintf("%d drift", drift))
	}
	if blocked > 0 {
		parts = append(parts, fmt.Sprintf("%d blocked", blocked))
	}
	return strings.Join(parts, ", ")
}

// nonOK 返回所有非 ok 状态的槽位。
func nonOK(slots []model.Slot) []model.Slot {
	out := make([]model.Slot, 0, len(slots))
	for _, s := range slots {
		if s.State != model.StateOK {
			out = append(out, s)
		}
	}
	return out
}

// writeSlotLines 按状态、ID、明细三列对齐输出槽位行。
func writeSlotLines(w io.Writer, slots []model.Slot) {
	// 先算最宽 ID，保证同一批输出的明细列对齐。
	width := 0
	for _, s := range slots {
		if n := len(s.ID()); n > width {
			width = n
		}
	}
	for _, s := range slots {
		detail := ""
		if s.State == model.StateBlocked {
			// blocked 行显示原因码与提示；其余行显示当前值 → 目标值。
			detail = s.Code + ": " + s.Hint
		} else {
			detail = s.From + " → " + s.To
		}
		fmt.Fprintf(w, "%-9s%-*s%s\n", string(s.State), width+2, s.ID(), detail)
	}
}

// CheckText 渲染 check 的文本输出：一致时只输出一行，否则列出非 ok 槽位与统计。
func CheckText(w io.Writer, slots []model.Slot) {
	bad := nonOK(slots)
	if len(bad) == 0 {
		fmt.Fprintln(w, "all consistent")
		return
	}
	writeSlotLines(w, bad)
	ok, drift, blocked := countStates(slots)
	fmt.Fprintf(w, "%d slots: %s\n", len(slots), countsText(ok, drift, blocked))
}

// SyncText 渲染 sync 成功写入（或 --dry-run）后的文本输出。
func SyncText(w io.Writer, slots []model.Slot, dryRun bool) {
	ok, drift, blocked := countStates(slots)
	if blocked > 0 {
		CheckText(w, slots)
		return
	}
	if drift == 0 {
		fmt.Fprintln(w, "all consistent")
		return
	}
	files := map[string]bool{}
	for _, s := range slots {
		if s.State == model.StateDrift {
			files[s.Target.File] = true
		}
	}
	verb := "written"
	if dryRun {
		verb = "would be written"
	}
	_ = ok
	fmt.Fprintf(w, "%s across %s\n", slotCount(drift, verb), fileCount(len(files)))
}

// DescribeText 以文本形式渲染工具能力描述。
func DescribeText(w io.Writer, version string, cfg ConfigInfo) {
	fmt.Fprintf(w, "facts %s\n", version)
	fmt.Fprintln(w, "commands: check sync get list set unset attach detach describe")
	fmt.Fprintln(w, "states: ok drift blocked")
	fmt.Fprintln(w, "blockedCodes: missing ambiguous tampered protected encoding too_large")
	fmt.Fprintln(w, "errorCodes: E_CONFIG E_ARGS E_NOT_FOUND E_DUPLICATE E_IN_USE E_FORMAT E_ENV E_IO")
	fmt.Fprintln(w, "formats: json json5 pattern inline")
	fmt.Fprintf(w, "config: %s（回退 %s）；用 %s <file> 指定\n", cfg.Default, cfg.Candidates[len(cfg.Candidates)-1], cfg.Flag)
	fmt.Fprintln(w, "limits: maxFileBytes=2097152 maxPatternChars=256")
}

// GetText 渲染 get 的文本输出：事实值外加每个受管位置的状态。
func GetText(w io.Writer, key string, value model.Value, rows []GetRow) {
	fmt.Fprintf(w, "%s = %s\n", key, value.Literal())
	if len(rows) == 0 {
		fmt.Fprintln(w, "0 files: none")
		return
	}
	fileW, formatW, valueW := 0, 0, 0
	for _, r := range rows {
		v := r.From
		if r.State == string(model.StateBlocked) {
			v = "—"
		}
		fileW, formatW, valueW = maxInt(fileW, len(r.File)), maxInt(formatW, len(r.Format)), maxInt(valueW, len(v))
	}
	for _, r := range rows {
		v := r.From
		if r.State == string(model.StateBlocked) {
			v = "—"
		}
		fmt.Fprintf(w, "  %-*s%-*s%-*s%s\n", fileW+2, r.File, formatW+2, r.Format, valueW+3, v, r.Label())
	}
	fmt.Fprintf(w, "%s: %s\n", fileCount(len(rows)), getCounts(rows))
}

// getCounts 渲染 get 输出的状态/原因码统计。
func getCounts(rows []GetRow) string {
	counts := map[string]int{}
	for _, r := range rows {
		if r.State == string(model.StateBlocked) {
			counts[r.Code]++
		} else {
			counts[r.State]++
		}
	}
	var parts []string
	if counts["ok"] > 0 {
		parts = append(parts, fmt.Sprintf("%d ok", counts["ok"]))
	}
	if counts["drift"] > 0 {
		parts = append(parts, fmt.Sprintf("%d drift", counts["drift"]))
	}
	for _, code := range []string{"missing", "ambiguous", "tampered", "protected", "encoding", "too_large"} {
		if counts[code] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[code], code))
		}
	}
	return strings.Join(parts, ", ")
}

// ListFactsText 渲染 list 的文本输出（每行一个事实）。
func ListFactsText(w io.Writer, rows []ListFactRow) {
	keyW, valueW := 0, 0
	for _, r := range rows {
		keyW, valueW = maxInt(keyW, len(r.Key)), maxInt(valueW, len(r.Value.Literal()))
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-*s%-*s%s\n", keyW+2, r.Key, valueW+2, r.Value.Literal(), fileCount(r.Files))
	}
}

// ListFilesText 渲染 list --files 的文本输出（每行一个目标）。
func ListFilesText(w io.Writer, rows []ListFileRow) {
	fileW, formatW := 0, 0
	for _, r := range rows {
		fileW, formatW = maxInt(fileW, len(r.File)), maxInt(formatW, len(r.Format))
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-*s%-*s%s\n", fileW+2, r.File, formatW+2, r.Format, r.Locator)
	}
}

// maxInt 返回两个整数中的较大者。
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
