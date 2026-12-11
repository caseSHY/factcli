package report

import (
	"fmt"
	"io"
	"strings"

	"facts/internal/model"
)

func slotCount(n int, suffix string) string {
	if n == 1 {
		return "1 slot " + suffix
	}
	return fmt.Sprintf("%d slots %s", n, suffix)
}

func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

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

func nonOK(slots []model.Slot) []model.Slot {
	out := make([]model.Slot, 0, len(slots))
	for _, s := range slots {
		if s.State != model.StateOK {
			out = append(out, s)
		}
	}
	return out
}

func writeSlotLines(w io.Writer, slots []model.Slot) {
	width := 0
	for _, s := range slots {
		if n := len(s.ID()); n > width {
			width = n
		}
	}
	for _, s := range slots {
		detail := ""
		if s.State == model.StateBlocked {
			detail = s.Code + ": " + s.Hint
		} else {
			detail = s.From + " → " + s.To
		}
		fmt.Fprintf(w, "%-9s%-*s%s\n", string(s.State), width+2, s.ID(), detail)
	}
}

// CheckText renders check output.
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

// SyncText renders sync output after a successful write (or dry-run).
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

// DescribeText renders the capability description as text.
func DescribeText(w io.Writer, version string, cfg ConfigInfo) {
	fmt.Fprintf(w, "facts %s\n", version)
	fmt.Fprintln(w, "commands: check sync get list set unset attach detach describe")
	fmt.Fprintln(w, "states: ok drift blocked")
	fmt.Fprintln(w, "blockedCodes: missing ambiguous tampered protected encoding too_large")
	fmt.Fprintln(w, "errorCodes: E_CONFIG E_ARGS E_NOT_FOUND E_DUPLICATE E_IN_USE E_FORMAT E_ENV E_IO")
	fmt.Fprintln(w, "formats: json json5 marker pattern")
	fmt.Fprintf(w, "config: %s（回退 %s）；用 %s <file> 指定\n", cfg.Default, cfg.Candidates[len(cfg.Candidates)-1], cfg.Flag)
	fmt.Fprintln(w, "limits: maxFileBytes=2097152 maxPatternChars=256")
}

// GetText renders get output.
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

// ListFactsText renders list output (one row per fact).
func ListFactsText(w io.Writer, rows []ListFactRow) {
	keyW, valueW := 0, 0
	for _, r := range rows {
		keyW, valueW = maxInt(keyW, len(r.Key)), maxInt(valueW, len(r.Value.Literal()))
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-*s%-*s%s\n", keyW+2, r.Key, valueW+2, r.Value.Literal(), fileCount(r.Files))
	}
}

// ListFilesText renders list --files output (one row per target).
func ListFilesText(w io.Writer, rows []ListFileRow) {
	fileW, formatW := 0, 0
	for _, r := range rows {
		fileW, formatW = maxInt(fileW, len(r.File)), maxInt(formatW, len(r.Format))
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%-*s%-*s%s\n", fileW+2, r.File, formatW+2, r.Format, r.Locator)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
