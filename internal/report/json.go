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

// ConfigInfo describes where the authoritative facts file is looked up.
type ConfigInfo struct {
	Flag       string   `json:"flag"`
	Default    string   `json:"default"`
	Candidates []string `json:"candidates"`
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
	Config       ConfigInfo    `json:"config"`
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
func DescribeJSON(w io.Writer, version string, cfg ConfigInfo) {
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
		Config:       cfg,
		Limits:       limitsJSON{MaxFileBytes: 2 << 20, MaxPatternChars: MaxPatternChars},
	})
}

// ValueOut converts a fact value to its JSON-typed form.
func ValueOut(v model.Value) any {
	switch v.Kind {
	case model.KindNumber:
		return json.Number(v.Num)
	case model.KindBool:
		return v.Bool
	default:
		return v.Str
	}
}

// GetRow is one managed location in get output.
type GetRow struct {
	ID      string
	File    string
	Format  string
	Locator string
	State   string
	Code    string
	From    string
}

// Label is the state label: the blocked code for blocked rows, else the state.
func (r GetRow) Label() string {
	if r.State == string(model.StateBlocked) {
		return r.Code
	}
	return r.State
}

type getFactJSON struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

type getTargetJSON struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	Format  string `json:"format"`
	Locator string `json:"locator"`
	State   string `json:"state"`
	From    string `json:"from,omitempty"`
	Code    string `json:"code,omitempty"`
}

type getSummaryJSON struct {
	OK      int `json:"ok"`
	Drift   int `json:"drift"`
	Blocked int `json:"blocked"`
}

type getEnvelope struct {
	Schema  int             `json:"schema"`
	Tool    string          `json:"tool"`
	Version string          `json:"version"`
	Command string          `json:"command"`
	OK      bool            `json:"ok"`
	Fact    getFactJSON     `json:"fact"`
	Targets []getTargetJSON `json:"targets"`
	Summary getSummaryJSON  `json:"summary"`
}

// GetJSON renders get --json.
func GetJSON(w io.Writer, version, key string, value model.Value, rows []GetRow) {
	targets := make([]getTargetJSON, 0, len(rows))
	ok, drift, blocked := 0, 0, 0
	for _, r := range rows {
		targets = append(targets, getTargetJSON{ID: r.ID, File: r.File, Format: r.Format, Locator: r.Locator, State: r.State, From: r.From, Code: r.Code})
		switch {
		case r.State == string(model.StateBlocked):
			blocked++
		case r.State == string(model.StateDrift):
			drift++
		default:
			ok++
		}
	}
	writeJSON(w, getEnvelope{Schema: SchemaVersion, Tool: ToolName, Version: version, Command: "get", OK: true,
		Fact: getFactJSON{Key: key, Value: ValueOut(value)}, Targets: targets, Summary: getSummaryJSON{OK: ok, Drift: drift, Blocked: blocked}})
}

// ListFactRow is one fact row in list output.
type ListFactRow struct {
	Key   string
	Value model.Value
	Files int
}

// ListFileRow is one managed file row in list --files output.
type ListFileRow struct {
	File    string
	Format  string
	Locator string
	Fact    string
}

type listFactJSON struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
	Files int    `json:"files"`
}

type listFileJSON struct {
	File    string `json:"file"`
	Format  string `json:"format"`
	Locator string `json:"locator"`
	Fact    string `json:"fact"`
}

type listEnvelope struct {
	Schema  int            `json:"schema"`
	Tool    string         `json:"tool"`
	Version string         `json:"version"`
	Command string         `json:"command"`
	OK      bool           `json:"ok"`
	Facts   []listFactJSON `json:"facts,omitempty"`
	Files   []listFileJSON `json:"files,omitempty"`
}

// ListJSON renders list --json.
func ListJSON(w io.Writer, version string, facts []ListFactRow, files []ListFileRow) {
	env := listEnvelope{Schema: SchemaVersion, Tool: ToolName, Version: version, Command: "list", OK: true}
	for _, f := range facts {
		env.Facts = append(env.Facts, listFactJSON{Key: f.Key, Value: ValueOut(f.Value), Files: f.Files})
	}
	for _, f := range files {
		env.Files = append(env.Files, listFileJSON{File: f.File, Format: f.Format, Locator: f.Locator, Fact: f.Fact})
	}
	writeJSON(w, env)
}

// SlotInfo describes the slot a maintenance command registered or repaired.
type SlotInfo struct {
	ID    string `json:"id"`
	Fact  string `json:"fact"`
	State string `json:"state"`
	To    string `json:"to,omitempty"`
}

type maintenanceEnvelope struct {
	Schema  int       `json:"schema"`
	Tool    string    `json:"tool"`
	Version string    `json:"version"`
	Command string    `json:"command"`
	OK      bool      `json:"ok"`
	Changed bool      `json:"changed"`
	Key     string    `json:"key,omitempty"`
	Value   any       `json:"value,omitempty"`
	Slot    *SlotInfo `json:"slot,omitempty"`
	Removed *int      `json:"removed,omitempty"`
	Diff    string    `json:"diff,omitempty"`
}

// MaintenanceJSON renders the shared maintenance command envelope.
func MaintenanceJSON(w io.Writer, version, command string, changed bool, key string, value any, slot *SlotInfo, removed *int, diff string) {
	writeJSON(w, maintenanceEnvelope{Schema: SchemaVersion, Tool: ToolName, Version: version, Command: command, OK: true,
		Changed: changed, Key: key, Value: value, Slot: slot, Removed: removed, Diff: diff})
}
