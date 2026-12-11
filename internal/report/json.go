// Package report 把求值结果渲染为文本或 JSON 输出。
//
// JSON 输出带 schema 版本号，字段顺序与取值属于对外契约；文本输出面向
// 人和 hook 脚本，保持稳定、简洁。本包只读不写。
package report

import (
	"encoding/json"
	"github.com/caseSHY/factcli/internal/model"
	"io"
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

// slotsJSONFor 把非 ok 槽位序列化为对外 JSON 结构。
func slotsJSONFor(slots []model.Slot) []any {
	// 用非 nil 空切片保证一致时输出 [] 而不是 null，方便脚本消费。
	out := make([]any, 0, len(slots))
	for _, s := range slots {
		switch s.State {
		case model.StateDrift:
			out = append(out, driftSlotJSON{
				ID: s.ID(), State: string(s.State), Fact: s.Target.Fact,
				File: s.Target.File, Format: s.Target.Format, Locator: s.Target.Locator(),
				Lossy: s.Lossy, From: s.From, To: s.To, Next: "facts sync",
			})
		case model.StateBlocked:
			out = append(out, blockedSlotJSON{
				ID: s.ID(), State: string(s.State), Code: s.Code, Hint: s.Hint, Next: nil,
			})
		}
	}
	return out
}

// CheckJSON 渲染 check 的 JSON 结果；slots 只输出非 ok 的槽位。
func CheckJSON(w io.Writer, version, command string, slots []model.Slot) {
	ok, drift, blocked := countStates(slots)
	writeJSON(w, checkEnvelope{
		Schema: SchemaVersion, Tool: ToolName, Version: version, Command: command,
		OK: drift == 0 && blocked == 0, Summary: summaryJSON{OK: ok, Drift: drift, Blocked: blocked},
		Slots: slotsJSONFor(slots),
	})
}

// writtenJSON 是 sync 实际写入统计。
type writtenJSON struct {
	Files int `json:"files"`
	Slots int `json:"slots"`
}

// syncEnvelope 是 sync 的 JSON 契约：
// summary 保留写入前统计（兼容旧字段），before/written/after 明确区分三阶段；
// ok 表示命令是否成功完成（无 blocked 且写入后复核通过；dry-run 时不要求落盘）。
type syncEnvelope struct {
	Schema  int         `json:"schema"`
	Tool    string      `json:"tool"`
	Version string      `json:"version"`
	Command string      `json:"command"`
	OK      bool        `json:"ok"`
	Summary summaryJSON `json:"summary"`
	Before  summaryJSON `json:"before"`
	Written writtenJSON `json:"written"`
	After   summaryJSON `json:"after"`
	Slots   []any       `json:"slots"`
}

// SyncJSON 渲染 sync 的 JSON 结果；before/after 使用 Slot 计数快照。
func SyncJSON(w io.Writer, version string, slots []model.Slot,
	beforeOK, beforeDrift, beforeBlocked, writtenFiles, writtenSlots,
	afterOK, afterDrift, afterBlocked int, commandOK bool) {
	writeJSON(w, syncEnvelope{
		Schema: SchemaVersion, Tool: ToolName, Version: version, Command: "sync",
		OK:      commandOK,
		Summary: summaryJSON{OK: beforeOK, Drift: beforeDrift, Blocked: beforeBlocked},
		Before:  summaryJSON{OK: beforeOK, Drift: beforeDrift, Blocked: beforeBlocked},
		Written: writtenJSON{Files: writtenFiles, Slots: writtenSlots},
		After:   summaryJSON{OK: afterOK, Drift: afterDrift, Blocked: afterBlocked},
		Slots:   slotsJSONFor(slots),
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
