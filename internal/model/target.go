package model

// 支持的目标格式。
const (
	// FormatJSON 表示按 JSON 路径定位。
	FormatJSON = "json"
	// FormatJSON5 表示按 JSON5 路径定位（文件可含注释、裸 key、单引号等）。
	FormatJSON5 = "json5"
	// FormatMarker 表示按注释标记对定位。
	FormatMarker = "marker"
	// FormatPattern 表示按单通配符模板定位。
	FormatPattern = "pattern"
	// FormatInline 表示按内联事实标记定位：{facts.<fact-key>:<value>}。
	FormatInline = "inline"
)

// 写回值时支持的编码方式。
const (
	// EncodeJSON 表示写成 JSON 字面量（字符串带引号并转义）。
	EncodeJSON = "json"
	// EncodeRaw 表示原样写入（不加引号、不转义）。
	EncodeRaw = "raw"
)

// Target 声明“某文件中的某个位置是某事实的一份副本”。
type Target struct {
	// Fact 是事实 key。
	Fact string
	// File 是仓库内相对路径，使用 '/' 分隔。
	File string
	// Format 是定位格式：json/json5/marker/pattern。
	Format string
	// Path 是 json/json5 的路径表达式。
	Path string
	// Marker 是 marker 名字；为空时回退为 Fact。
	Marker string
	// Pattern 是 pattern 模板，必须恰好包含一个 '*'。
	Pattern string
	// Encode 是写回编码：json/raw；为空时按 Format 推断。
	Encode string
	// MarkerSet / EncodeSet 记录配置里是否显式出现了该可选字段，
	// 用于区分“未填”与“显式填了默认值”。
	MarkerSet bool
	EncodeSet bool
}

// MarkerName 返回生效的 marker 名字：显式名字优先，否则用事实 key。
func (t Target) MarkerName() string {
	if t.Marker != "" {
		return t.Marker
	}
	return t.Fact
}

// EncodeKind 返回生效的写回编码：显式指定优先，否则按格式推断
// （json/json5 用 json 编码，其余用 raw）。
func (t Target) EncodeKind() string {
	if t.Encode != "" {
		return t.Encode
	}
	switch t.Format {
	case FormatJSON, FormatJSON5:
		return EncodeJSON
	default:
		return EncodeRaw
	}
}

// Locator 返回报告中使用的稳定 locator 片段：路径、marker 名或 "pattern"。
func (t Target) Locator() string {
	switch t.Format {
	case FormatJSON, FormatJSON5:
		return t.Path
	case FormatMarker:
		return t.MarkerName()
	case FormatPattern:
		return "pattern"
	case FormatInline:
		// 同一文件可登记多个不同 fact 的 inline 目标，locator 带 fact 保证 ID 唯一。
		return "inline:" + t.Fact
	}
	return ""
}

// SortLocator 返回目标的规范排序键，保证不同格式的登记项也有稳定顺序。
func (t Target) SortLocator() string {
	switch t.Format {
	case FormatJSON, FormatJSON5:
		return t.Path
	case FormatMarker:
		return "marker:" + t.MarkerName()
	case FormatPattern:
		return "pattern:" + t.Pattern
	case FormatInline:
		return "inline:" + t.Fact
	}
	return ""
}

// FileLocator 返回 list --files 中展示给人看的 locator。
func (t Target) FileLocator() string {
	switch t.Format {
	case FormatMarker:
		return t.MarkerName()
	case FormatPattern:
		return t.Pattern
	case FormatInline:
		return "inline:" + t.Fact
	default:
		return t.Path
	}
}
