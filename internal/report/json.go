package report

import (
	"encoding/json"
	"io"

	"facts/internal/errs"
	"facts/internal/model"
)

// SchemaVersion is the JSON output schema number.
const SchemaVersion = 1

// ToolName identifies the tool in JSON output.
const ToolName = "facts"

// MaxPatternChars is the pattern template length limit.
const MaxPatternChars = 256

type summaryJSON struct {
	OK      int `json:"ok"`
	Drift   int `json:"drift"`
	Blocked int `json:"blocked"`
}

type checkEnvelope struct {
	Schema  int         `json:"schema"`
	Tool    string      `json:"tool"`
	Version string      `json:"version"`
	Command string      `json:"command"`
	OK      bool        `json:"ok"`
	Summary summaryJSON `json:"summary"`
	Slots   []any       `json:"slots"`
}

type driftSlotJSON struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Fact    string `json:"fact"`
	File    string `json:"file"`
	Format  string `json:"format"`
	Locator string `json:"locator"`
	Lossy   bool   `json:"lossy"`
	From    string `json:"from"`
	To      string `json:"to"`
	Next    string `json:"next"`
}

type blockedSlotJSON struct {
	ID    string  `json:"id"`
	State string  `json:"state"`
	Code  string  `json:"code"`
	Hint  string  `json:"hint"`
	Next  *string `json:"next"`
}

type hookEnvelope struct {
	Schema   int     `json:"schema"`
	Decision string  `json:"decision"`
	Code     string  `json:"code"`
	Reason   string  `json:"reason"`
	Fix      *string `json:"fix"`
}

type commandJSON struct {
	Name   string `json:"name"`
	Writes bool   `json:"writes"`
}

type limitsJSON struct {
	MaxFileBytes    int `json:"maxFileBytes"`
	MaxPatternChars int `json:"maxPatternChars"`
}

type describeEnvelope struct {
	Schema       int           `json:"schema"`
	Tool         string        `json:"tool"`
	Version      string        `json:"version"`
	Commands     []commandJSON `json:"commands"`
	States       []string      `json:"states"`
	BlockedCodes []string      `json:"blockedCodes"`
	ErrorCodes   []string      `json:"errorCodes"`
	Formats      []string      `json:"formats"`
	Limits       limitsJSON    `json:"limits"`
}

func writeJSON(w io.Writer, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = w.Write(append(data, '\n'))
}

func countStates(slots []model.Slot) (ok, drift, blocked int) {
	for _, s := range slots {
		switch s.State {
		case model.StateOK:
			ok++
		case model.StateDrift:
			drift++
		case model.StateBlocked:
			blocked++
		}
	}
	return ok, drift, blocked
}

// CheckJSON renders the check/sync envelope. Slots contains only non-ok states.
func CheckJSON(w io.Writer, version, command string, slots []model.Slot) {
	slotsJSON := make([]any, 0, len(slots))
	for _, s := range slots {
		switch s.State {
		case model.StateDrift:
			slotsJSON = append(slotsJSON, driftSlotJSON{
				ID: s.ID(), State: string(s.State), Fact: s.Target.Fact,
				File: s.Target.File, Format: s.Target.Format, Locator: s.Target.Locator(),
				Lossy: s.Lossy, From: s.From, To: s.To, Next: "facts sync",
			})
		case model.StateBlocked:
			slotsJSON = append(slotsJSON, blockedSlotJSON{
				ID: s.ID(), State: string(s.State), Code: s.Code, Hint: s.Hint, Next: nil,
			})
		}
	}
	ok, drift, blocked := countStates(slots)
	writeJSON(w, checkEnvelope{
		Schema: SchemaVersion, Tool: ToolName, Version: version, Command: command,
		OK: drift == 0 && blocked == 0, Summary: summaryJSON{OK: ok, Drift: drift, Blocked: blocked}, Slots: slotsJSON,
	})
}

// HookJSON renders the single-line hook decision, or nothing when consistent.
func HookJSON(w io.Writer, slots []model.Slot) {
	ok, drift, blocked := countStates(slots)
	if ok == len(slots) {
		return
	}
	env := hookEnvelope{Schema: SchemaVersion, Decision: "block"}
	if blocked > 0 {
		for _, s := range slots {
			if s.State == model.StateBlocked {
				env.Code = s.Code
				break
			}
		}
		env.Reason = slotCount(blocked, "blocked")
		env.Fix = nil
	} else {
		env.Code = "drift"
		env.Reason = slotCount(drift, "drifted")
		fix := "facts sync"
		env.Fix = &fix
	}
	writeJSON(w, env)
}

// DescribeJSON renders the capability description.
func DescribeJSON(w io.Writer, version string) {
	writeJSON(w, describeEnvelope{
		Schema: SchemaVersion, Tool: ToolName, Version: version,
		Commands: []commandJSON{
			{Name: "check"}, {Name: "sync", Writes: true}, {Name: "get"}, {Name: "list"},
			{Name: "set", Writes: true}, {Name: "unset", Writes: true},
			{Name: "attach", Writes: true}, {Name: "detach", Writes: true}, {Name: "describe"},
		},
		States:       []string{"ok", "drift", "blocked"},
		BlockedCodes: []string{errs.BlockMissing, errs.BlockAmbiguous, errs.BlockTampered, errs.BlockProtected, errs.BlockEncoding, errs.BlockTooLarge},
		ErrorCodes:   []string{errs.EConfig, errs.EArgs, errs.ENotFound, errs.EDuplicate, errs.EInUse, errs.EFormat, errs.EEnv, errs.EIO},
		Formats:      []string{"json", "json5", "marker", "pattern"},
		Limits:       limitsJSON{MaxFileBytes: 2 << 20, MaxPatternChars: MaxPatternChars},
	})
}
