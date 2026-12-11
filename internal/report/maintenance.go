// 本文件实现 get/list 与维护命令的 JSON 输出。
package report

import (
	"encoding/json"
	"github.com/caseSHY/factcli/internal/model"
	"io"
)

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
