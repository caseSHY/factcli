package model

// State is the verdict for one slot.
type State string

// The three verdicts. Exit codes follow the same classification: 0 / 1 / 2.
const (
	StateOK      State = "ok"
	StateDrift   State = "drift"
	StateBlocked State = "blocked"
)

// Slot is one target resolved to concrete byte ranges inside one file.
type Slot struct {
	Target Target
	State  State
	Spans  []Span
	From   string
	To     string
	Code   string
	Hint   string
	Lossy  bool
}

// ID is the report identifier: file#locator.
func (s Slot) ID() string {
	return s.Target.File + "#" + s.Target.Locator()
}
