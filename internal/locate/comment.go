package locate

import (
	"path"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
)

// commentStyle 描述某类文件接受的注释语法，用于 inline append 生成合法行。
type commentStyle struct {
	// html 为 true 时使用 <!-- --> 形式，否则用行注释前缀。
	html bool
	// line 是行注释前缀，如 "//" 或 "#"；html 为 true 时为空。
	line string
}

// commentStyleFor 按文件扩展名（少量无扩展名文件名特判）查注释表。
// 扩展名不在表内时返回 E_FORMAT。
func commentStyleFor(file string) (commentStyle, error) {
	base := path.Base(file)
	switch strings.ToLower(path.Ext(base)) {
	case ".md", ".html", ".htm", ".xml", ".svg", ".vue":
		return commentStyle{html: true}, nil
	case ".js", ".ts", ".ets", ".jsx", ".java", ".kt", ".rs", ".go", ".c", ".cpp", ".cs", ".swift", ".php":
		return commentStyle{line: "//"}, nil
	case ".py", ".rb", ".sh", ".yaml", ".yml", ".toml", ".ini", ".conf", ".properties", ".mk":
		return commentStyle{line: "#"}, nil
	}
	if base == "Dockerfile" || base == "Makefile" {
		return commentStyle{line: "#"}, nil
	}
	return commentStyle{}, errs.New(errs.EFormat, "%s 的扩展名不在注释表内", file)
}

// SupportsTextFormat 报告 file 是否有已知文本/注释语法，可用于自动推断 inline。
func SupportsTextFormat(file string) bool {
	_, err := commentStyleFor(file)
	return err == nil
}
