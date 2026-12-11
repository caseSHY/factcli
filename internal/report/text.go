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
func DescribeText(w io.Writer, version string) {
	fmt.Fprintf(w, "facts %s\n", version)
	fmt.Fprintln(w, "commands: check sync get list set unset attach detach describe")
	fmt.Fprintln(w, "states: ok drift blocked")
	fmt.Fprintln(w, "blockedCodes: missing ambiguous tampered protected encoding too_large")
	fmt.Fprintln(w, "errorCodes: E_CONFIG E_ARGS E_NOT_FOUND E_DUPLICATE E_IN_USE E_FORMAT E_ENV E_IO")
	fmt.Fprintln(w, "formats: json json5 marker pattern")
	fmt.Fprintln(w, "limits: maxFileBytes=2097152 maxPatternChars=256")
}
