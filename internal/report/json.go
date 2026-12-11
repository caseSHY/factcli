// Package report 把求值结果渲染为文本或 JSON 输出。
//
// JSON 输出带 schema 版本号，字段顺序与取值属于对外契约；文本输出面向
// 人和 hook 脚本，保持稳定、简洁。本包只读不写。
package report

import (
	"encoding/json"
	"io"

	"facts/internal/errs"
	"facts/internal/model"
)

// SchemaVersion 是 JSON 输出使用的 schema 编号。
const SchemaVersion = 1

// ToolName 是 JSON 输出中标识工具名的常量。
const ToolName = "facts"

// MaxPatternChars 是 pattern 模板长度上限（与 locate 保持一致，用于 describe 输出）。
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

// ConfigInfo 描述权威事实文件的查找方式（--config 选项、默认名与候选列表）。
type ConfigInfo struct {
	// Flag 是显式指定配置文件的命令行选项名。
	Flag string `json:"flag"`
	// Default 是默认使用的事实文件名。
	Default string `json:"default"`
	// Candidates 是自动发现时依次尝试的文件名。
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

// writeJSON 把值编码为单行 JSON 并追加换行；编码失败时静默返回（输出尽力而为）。
func writeJSON(w io.Writer, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = w.Write(append(data, '\n'))
}

// countStates 统计槽位各状态的数量。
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

// CheckJSON 渲染 check/sync 的 JSON 结果；slots 只输出非 ok 的槽位。
func CheckJSON(w io.Writer, version, command string, slots []model.Slot) {
	// 用非 nil 空切片保证一致时输出 [] 而不是 null，方便脚本消费。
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

// HookJSON 渲染单行 hook 决策；全部一致时不输出任何内容。
func HookJSON(w io.Writer, slots []model.Slot) {
	ok, drift, blocked := countStates(slots)
	if ok == len(slots) {
		return
	}
	env := hookEnvelope{Schema: SchemaVersion, Decision: "block"}
	// blocked 优先于 drift：存在 blocked 时 hook 应报告第一个阻止原因，
	// 因为 blocked 需要人工介入，不是跑一次 sync 就能修复的。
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

// DescribeJSON 渲染工具能力描述（命令、状态、错误码、格式与限制）。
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

// ValueOut 把事实值转换为 JSON 原生类型（数字保留字面量精度，避免 float 截断）。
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

// GetRow 是 get 输出中的一行受管位置。
type GetRow struct {
	// ID 是 file#locator 形式的稳定标识。
	ID string
	// File 是受管文件相对路径。
	File string
	// Format 是定位格式。
	Format string
	// Locator 是文件内定位片段。
	Locator string
	// State 是槽位状态。
	State string
	// Code 是 blocked 时的原因码。
	Code string
	// From 是文件中当前的取值。
	From string
}

// Label 是状态标签：blocked 行显示原因码，其余显示状态本身。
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

// GetJSON 渲染 get --json。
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

// ListFactRow 是 list 输出中的一行事实。
type ListFactRow struct {
	// Key 是事实 key。
	Key string
	// Value 是事实值。
	Value model.Value
	// Files 是引用该事实的目标数量。
	Files int
}

// ListFileRow 是 list --files 输出中的一行受管文件。
type ListFileRow struct {
	// File 是受管文件相对路径。
	File string
	// Format 是定位格式。
	Format string
	// Locator 是给人看的定位片段。
	Locator string
	// Fact 是该位置对应的事实 key。
	Fact string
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

// ListJSON 渲染 list --json；facts 与 files 只有一个非空。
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

// SlotInfo 描述维护命令登记或修复的槽位。
type SlotInfo struct {
	// ID 是 file#locator 形式的稳定标识。
	ID string `json:"id"`
	// Fact 是该槽位对应的事实 key。
	Fact string `json:"fact"`
	// State 是命令执行后的状态。
	State string `json:"state"`
	// To 是仍需写入的目标值（drift 时才有意义）。
	To string `json:"to,omitempty"`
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

// MaintenanceJSON 渲染 set/unset/attach/detach 共用的维护命令结果。
func MaintenanceJSON(w io.Writer, version, command string, changed bool, key string, value any, slot *SlotInfo, removed *int, diff string) {
	writeJSON(w, maintenanceEnvelope{Schema: SchemaVersion, Tool: ToolName, Version: version, Command: command, OK: true,
		Changed: changed, Key: key, Value: value, Slot: slot, Removed: removed, Diff: diff})
}
