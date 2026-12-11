package json5_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/caseSHY/factcli/internal/json5"
)

// FuzzNormalize 验证 JSON5 归一化器面对任意输入不会 panic，
// 且成功输出必须是严格 JSON、再次归一化保持幂等。
func FuzzNormalize(f *testing.F) {
	seeds := []string{
		`{a:1}`,
		"// 注释\n{version:1}",
		`'x'`,
		`[1,2,]`,
		`{"a":"\u0041"}`,
		`0x10`,
		`{a:1,a:2}`,
		`{/*x*/a:'y'}`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		out, err := json5.Normalize(data)
		if err != nil {
			return
		}
		if !json.Valid(out) {
			t.Fatalf("Normalize 输出不是合法 JSON: 输入 %q 输出 %q", data, out)
		}
		again, err := json5.Normalize(out)
		if err != nil || !bytes.Equal(out, again) {
			t.Fatalf("Normalize 非幂等: %q -> %q -> %q (err=%v)", data, out, again, err)
		}
	})
}
