// 本文件实现 describe 命令的 JSON 能力清单输出。
package report

import (
	"github.com/caseSHY/factcli/internal/errs"
	"io"
)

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
		Formats:      []string{"json", "json5", "pattern", "inline"},
		Config:       cfg,
		Limits:       limitsJSON{MaxFileBytes: 2 << 20, MaxPatternChars: MaxPatternChars},
	})
}
