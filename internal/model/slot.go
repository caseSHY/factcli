package model

// State 是单个槽位的判定结果。
type State string

// 三种判定结果。退出码与之一一对应：0 / 1 / 2。
const (
	// StateOK 表示目标值与权威事实一致。
	StateOK State = "ok"
	// StateDrift 表示目标值已漂移，可通过 sync 修复。
	StateDrift State = "drift"
	// StateBlocked 表示无法安全判定或修复，需要人工处理。
	StateBlocked State = "blocked"
)

// Slot 是一个目标解析到某文件内具体字节区间后的求值结果。
type Slot struct {
	// Target 是产生该槽位的登记项。
	Target Target
	// State 是判定结果。
	State State
	// Spans 是命中的字节区间；marker/pattern 可能命中多处。
	Spans []Span
	// From 是目标文件中的当前取值（报告里取第一个命中区间）。
	From string
	// To 是修复时应当写入的取值。
	To string
	// Code 是 blocked 时的稳定原因码，取值见 errs.Block*。
	Code string
	// Hint 是 blocked 时给用户的提示。
	Hint string
	// Lossy 表示定位方式会整体覆盖命中区间，修复可能丢失区间内原有内容（pattern）。
	Lossy bool
}

// ID 返回报告标识：file#locator。
func (s Slot) ID() string {
	return s.Target.File + "#" + s.Target.Locator()
}
