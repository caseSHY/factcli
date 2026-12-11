package config_test

import (
	"testing"

	"github.com/caseSHY/factcli/internal/config"
)

// FuzzParseConfig 验证任意字节输入下事实文件解析不会 panic；
// 解析失败是正常结果，重点是边界/错误路径的健壮性。
func FuzzParseConfig(f *testing.F) {
	seeds := []string{
		`{"version":1,"facts":{},"targets":[]}`,
		`{version:1,facts:{a:"x"},targets:[]}`,
		"// c\n{version:1, facts:{a:'x',}, targets:[{fact:'a',file:'README.md',format:'inline',}],}",
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"pattern","pattern":"a*"}]}`,
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"a"}]}`,
		"\xef\xbb\xbf{version:1,facts:{a:0x10}}",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = config.Parse(data)
	})
}
