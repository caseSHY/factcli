package model

// Supported target formats.
const (
	FormatJSON    = "json"
	FormatJSON5   = "json5"
	FormatMarker  = "marker"
	FormatPattern = "pattern"
)

// Supported encodings for writing values back.
const (
	EncodeJSON = "json"
	EncodeRaw  = "raw"
)

// Target declares that one location in one file is a copy of one fact.
type Target struct {
	Fact    string
	File    string
	Format  string
	Path    string
	Marker  string
	Pattern string
	Encode  string
	// MarkerSet / EncodeSet record that the optional field was present.
	MarkerSet bool
	EncodeSet bool
}

// MarkerName returns the effective marker name.
func (t Target) MarkerName() string {
	if t.Marker != "" {
		return t.Marker
	}
	return t.Fact
}

// EncodeKind returns the effective encoding: explicit, else by format.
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

// Locator is the stable id fragment used in reports: path, marker name, or "pattern".
func (t Target) Locator() string {
	switch t.Format {
	case FormatJSON, FormatJSON5:
		return t.Path
	case FormatMarker:
		return t.MarkerName()
	case FormatPattern:
		return "pattern"
	}
	return ""
}

// SortLocator is the canonical sort key for targets.
func (t Target) SortLocator() string {
	switch t.Format {
	case FormatJSON, FormatJSON5:
		return t.Path
	case FormatMarker:
		return "marker:" + t.MarkerName()
	case FormatPattern:
		return "pattern:" + t.Pattern
	}
	return ""
}

// FileLocator is the human-facing locator shown by list --files.
func (t Target) FileLocator() string {
	switch t.Format {
	case FormatMarker:
		return t.MarkerName()
	case FormatPattern:
		return t.Pattern
	default:
		return t.Path
	}
}
