// Package config 负责加载、校验并以规范形式重写事实配置文件。
//
// 配置同时接受 JSON 与 JSON5：严格 JSON 走快速路径，其余先归一化为严格
// JSON 再交给 encoding/json 解码；两条路径都必须拒绝重复 key，避免配置歧义。
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/json5"
	"github.com/caseSHY/factcli/internal/model"
)

// CandidateNames 是可识别的事实文件名，按发现优先级排列。
var CandidateNames = []string{"facts.json5", "facts.json"}

// DefaultName 是首选（JSON5）事实文件名。
const DefaultName = "facts.json5"

// Config 是解析后的事实文件。
type Config struct {
	// Version 是配置 schema 版本，当前只支持 1。
	Version int
	// Facts 是权威事实表：key -> 值。
	Facts map[string]model.Value
	// Targets 是受管位置清单。
	Targets []model.Target

	// comments 是从原文件提取、供规范形重写时重新附着的注释集合。
	comments *commentSet
	// sourceHash / hasSource 记录读取时的文件哈希，供 SaveFile 检测外部编辑竞态。
	sourceHash [32]byte
	hasSource  bool
}

// Clone 返回深拷贝，供维护命令在“读-改-写”时避免污染原配置。
// map 与 slice 都会复制，元素本身是不可变值类型。
func (c *Config) Clone() *Config {
	cp := &Config{
		Version: c.Version, Facts: make(map[string]model.Value, len(c.Facts)),
		Targets: append([]model.Target(nil), c.Targets...), comments: c.comments,
		sourceHash: c.sourceHash, hasSource: c.hasSource,
	}
	for k, v := range c.Facts {
		cp.Facts[k] = v
	}
	return cp
}

// LoadFile 读取并校验一个事实文件。文件可以是 JSON5：注释、裸 key、
// 单引号与尾随逗号都会被接受。
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.New(errs.EIO, "读取 %s 失败: %v", path, err)
	}
	c, err := Parse(data)
	if err != nil {
		var ee *errs.Error
		if errors.As(err, &ee) {
			return nil, errs.New(ee.Code, "%s: %s", path, ee.Msg)
		}
		return nil, err
	}
	return c, nil
}

// Find 从 startDir 开始逐级向上查找第一个事实文件。
func Find(startDir string) (string, bool) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	for {
		for _, name := range CandidateNames {
			path := filepath.Join(dir, name)
			if st, err := os.Stat(path); err == nil && !st.IsDir() {
				return path, true
			}
		}
		// 到达文件系统根后停止，避免无限向上。
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// rawConfig 是配置的解码中间层；version/facts 用指针区分“字段缺失”与“零值”，
// 这样缺 version 或 facts 时可以给出明确错误。
type rawConfig struct {
	Version *json.Number                `json:"version"`
	Facts   *map[string]json.RawMessage `json:"facts"`
	Targets []rawTarget                 `json:"targets"`
}

// rawTarget 是 target 的解码中间层；可选字段用指针记录是否显式出现，
// 后续会转成 model.Target 的 EncodeSet。
type rawTarget struct {
	Fact    string  `json:"fact"`
	File    string  `json:"file"`
	Format  string  `json:"format"`
	Path    *string `json:"path"`
	Pattern *string `json:"pattern"`
	Encode  *string `json:"encode"`
}

// Parse 先把 JSON5 归一化为严格 JSON，再解码并做完整校验。
func Parse(data []byte) (*Config, error) {
	// 严格 JSON（包括本工具自己的规范输出）完全跳过 JSON5 归一化。
	normalized := data
	if json.Valid(data) {
		// 严格 JSON 快速路径仍需检测重复 key，避免与 JSON5 归一化路径语义不一致
		//（重复 key 会静默 last-wins，属于配置歧义）。
		if err := json5.CheckDuplicateKeys(data); err != nil {
			return nil, errs.New(errs.EConfig, "facts 配置非法: %v", err)
		}
	} else {
		var err error
		normalized, err = json5.Normalize(data)
		if err != nil {
			return nil, errs.New(errs.EConfig, "facts 配置非法: %v", err)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(normalized))
	dec.UseNumber()
	// 拒绝未知字段：拼错的配置项应显式报错，而不是被静默忽略。
	dec.DisallowUnknownFields()
	var raw rawConfig
	if err := dec.Decode(&raw); err != nil {
		return nil, errs.New(errs.EConfig, "facts 配置非法: %v", err)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	if raw.Version == nil {
		return nil, errs.New(errs.EConfig, "facts 配置缺少 version")
	}
	if n, err := raw.Version.Int64(); err != nil || n != 1 {
		// 当前 schema 只接受 version=1；未来升级需要显式迁移。
		return nil, errs.New(errs.EConfig, "version 必须是整数 1")
	}
	if raw.Facts == nil {
		return nil, errs.New(errs.EConfig, "facts 配置缺少 facts 对象")
	}
	c := &Config{Version: 1, Facts: make(map[string]model.Value, len(*raw.Facts))}
	for key, rawValue := range *raw.Facts {
		v, err := parseValue(rawValue)
		if err != nil {
			return nil, errs.New(errs.EConfig, "facts.%s: %v", key, err)
		}
		c.Facts[key] = v
	}
	for _, rt := range raw.Targets {
		t := model.Target{
			Fact: rt.Fact, File: rt.File, Format: rt.Format, EncodeSet: rt.Encode != nil,
		}
		if rt.Path != nil {
			t.Path = *rt.Path
		}
		if rt.Pattern != nil {
			t.Pattern = *rt.Pattern
		}
		if rt.Encode != nil {
			t.Encode = *rt.Encode
		}
		c.Targets = append(c.Targets, t)
	}
	if err := Validate(c); err != nil {
		return nil, errs.New(errs.EConfig, "%v", err)
	}
	// 提取可附着注释，后续维护命令重写配置时保留人工说明。
	c.comments = extractComments(data, c)
	// 记录源文件哈希：维护命令写回前复核，避免覆盖“读取后被外部编辑”的配置。
	c.sourceHash = sha256.Sum256(data)
	c.hasSource = true
	return c, nil
}

// ensureEOF 确认第一个 JSON 值之后没有多余内容（第二个值或尾随垃圾）。
func ensureEOF(dec *json.Decoder) error {
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errs.New(errs.EConfig, "facts 配置之后存在多余内容")
		}
		return errs.New(errs.EConfig, "facts 配置非法: %v", err)
	}
	return nil
}

// parseValue 按 JSON 值类型把原始消息解析为事实值。
func parseValue(raw json.RawMessage) (model.Value, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 {
		return model.Value{}, errors.New("值为空")
	}
	switch trim[0] {
	case '"':
		// 字符串：先按 JSON 解码，再复用 ValidateValue 做统一校验。
		var s string
		if err := json.Unmarshal(trim, &s); err != nil {
			return model.Value{}, err
		}
		v := model.String(s)
		if err := ValidateValue(v); err != nil {
			return model.Value{}, err
		}
		return v, nil
	case 't', 'f':
		// 布尔：严格 JSON 下只有 true/false 两个合法值。
		var b bool
		if err := json.Unmarshal(trim, &b); err != nil {
			return model.Value{}, err
		}
		return model.Boolean(b), nil
	default:
		// 其余按数字处理；null/数组等非法类型由 Unmarshal 报错。
		var n json.Number
		if err := json.Unmarshal(trim, &n); err != nil {
			return model.Value{}, errors.New("值只能是 string / number / bool")
		}
		v := model.Number(n.String())
		if err := ValidateValue(v); err != nil {
			return model.Value{}, err
		}
		return v, nil
	}
}

// looksLikeSecret 用常见密钥前缀与私钥标记做一次粗筛，
// 在配置层阻止把敏感信息写进仓库（宁可误报，不可漏报）。
func looksLikeSecret(s string) bool {
	for _, p := range []string{"AKIA", "ghp_", "gho_", "sk-"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return strings.Contains(s, "-----BEGIN ") && strings.Contains(s, "PRIVATE KEY-----")
}
