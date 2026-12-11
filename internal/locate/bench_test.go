package locate_test

import (
	"bytes"
	"testing"

	"github.com/caseSHY/factcli/internal/locate"
	"github.com/caseSHY/factcli/internal/model"
)

// benchJSON 生成一个约 1 MiB 的 JSON 对象，受管字段位于末尾。
func benchJSON(size int) []byte {
	payload := bytes.Repeat([]byte("x"), size)
	buf := make([]byte, 0, size+64)
	buf = append(buf, `{"pad":"`...)
	buf = append(buf, payload...)
	buf = append(buf, `","version":"2.4.0"}`...)
	return buf
}

// BenchmarkLocateJSONPath 验证 JSON 路径定位在 1 MiB 文件上的线性扫描性能。
func BenchmarkLocateJSONPath(b *testing.B) {
	content := benchJSON(1 << 20)
	target := model.Target{Fact: "v", File: "data.json", Format: model.FormatJSON, Path: "version"}
	b.ReportAllocs()
	b.SetBytes(int64(len(content)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := locate.Locate(content, target); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLocateInline 验证 8 KiB 文本中 inline 标记的线性扫描性能。
func BenchmarkLocateInline(b *testing.B) {
	content := append(bytes.Repeat([]byte("line\n"), 1000), []byte("{facts.v:2.4.0}\n")...)
	target := model.Target{Fact: "v", File: "README.md", Format: model.FormatInline}
	b.ReportAllocs()
	b.SetBytes(int64(len(content)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := locate.Locate(content, target); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPatternWorstCase 验证“大量前缀但 suffix 不存在”时 pattern 定位
// 在找到第一个前缀后直接结束，不会退化为 O(n²) 重复扫描。
func BenchmarkPatternWorstCase(b *testing.B) {
	content := bytes.Repeat([]byte("AAAA"), 256<<10) // 1 MiB
	target := model.Target{Fact: "v", File: "LICENSE", Format: model.FormatPattern, Pattern: "AAAA*ZZZZ"}
	b.ReportAllocs()
	b.SetBytes(int64(len(content)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := locate.Locate(content, target); err == nil {
			b.Fatal("期望 missing")
		}
	}
}
