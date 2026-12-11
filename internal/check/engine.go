// Package check 判定每个目标的状态（ok / drift / blocked），从不写文件。
//
// 它负责筛选受管文件、做安全防护（路径逃逸、符号链接、受保护文件、编码）、
// 定位取值并比较；真正的写回由上层（cli + write）完成。
package check

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"facts/internal/config"
	"facts/internal/errs"
	"facts/internal/locate"
	"facts/internal/model"
	"facts/internal/vcs"
)

// MaxFileBytes 是工具允许定位的最大文件大小（2 MiB），超出按 too_large 阻止。
const MaxFileBytes = 2 << 20

// Options 收窄参与求值的目标范围。
type Options struct {
	// Paths 是文件路径前缀（按 '/' 归一化），为空表示不过滤。
	Paths []string
	// Facts 是精确匹配的事实 key，为空表示不过滤。
	Facts []string
	// RequireClean 为 true 时，把 HEAD 之后被手工改过的受管区间标记为
	// blocked: tampered，避免覆盖用户的手工修改。
	RequireClean bool
}

// Result 是确定性的槽位集合，外加本次实际读取文件的哈希。
type Result struct {
	// Slots 是排序后的求值结果。
	Slots []model.Slot
	// Hashes 是 drift 文件的 sha256，供写入前做 TOCTOU 校验。
	Hashes map[string][32]byte
}

// Counts 返回各状态的槽位数量。
func (r *Result) Counts() (ok, drift, blocked int) {
	for _, s := range r.Slots {
		switch s.State {
		case model.StateOK:
			ok++
		case model.StateDrift:
			drift++
		case model.StateBlocked:
			blocked++
		}
	}
	return ok, drift, blocked
}

// ExitCode 把结果映射为 CLI 退出码：blocked 优先于 drift，drift 优先于 ok。
func (r *Result) ExitCode() int {
	_, drift, blocked := r.Counts()
	if blocked > 0 {
		return 2
	}
	if drift > 0 {
		return 1
	}
	return 0
}

// Run 求值 opts 选中的全部目标。
func Run(root string, cfg *config.Config, opts Options) (*Result, error) {
	return RunTargets(root, cfg, filterTargets(cfg.Targets, opts), opts)
}

// filterTargets 按路径前缀与事实 key 过滤登记项；未给过滤条件时原样返回。
func filterTargets(targets []model.Target, opts Options) []model.Target {
	if len(opts.Paths) == 0 && len(opts.Facts) == 0 {
		return targets
	}
	out := make([]model.Target, 0, len(targets))
	for _, t := range targets {
		if !matchesPath(t.File, opts.Paths) || !matchesFact(t.Fact, opts.Facts) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// matchesPath 报告 file 是否以任一前缀开头；前缀先做 '\\'→'/' 与 "./" 归一化。
func matchesPath(file string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, p := range prefixes {
		p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
		if strings.HasPrefix(file, p) {
			return true
		}
	}
	return false
}

// matchesFact 报告 fact 是否在期望的精确 key 列表中。
func matchesFact(fact string, wanted []string) bool {
	if len(wanted) == 0 {
		return true
	}
	for _, f := range wanted {
		if f == fact {
			return true
		}
	}
	return false
}

// RunTargets 对显式目标集合求值（attach 的预检查也复用它）。
func RunTargets(root string, cfg *config.Config, targets []model.Target, opts Options) (*Result, error) {
	// 先解析仓库根的真实路径：后续所有“符号链接是否逃逸”的判断都以它为基准。
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	// 同一批求值内缓存文件内容、哈希与目录解析结果，避免重复读盘。
	e := &engine{
		root: root, realRoot: realRoot, cfg: cfg, requireClean: opts.RequireClean,
		files: map[string]*fileInfo{}, hashes: map[string][32]byte{}, dirs: map[string]string{},
	}
	res := &Result{Hashes: e.hashes, Slots: make([]model.Slot, 0, len(targets))}
	for _, t := range targets {
		slot, err := e.evaluate(t)
		if err != nil {
			return nil, err
		}
		res.Slots = append(res.Slots, slot)
	}
	sortSlots(res.Slots)
	return res, nil
}

// sortSlots 按 (file, locator, sortLocator, fact) 稳定排序，保证输出确定。
func sortSlots(slots []model.Slot) {
	sort.SliceStable(slots, func(i, j int) bool {
		a, b := slots[i], slots[j]
		if a.Target.File != b.Target.File {
			return a.Target.File < b.Target.File
		}
		if a.Target.Locator() != b.Target.Locator() {
			return a.Target.Locator() < b.Target.Locator()
		}
		if a.Target.SortLocator() != b.Target.SortLocator() {
			return a.Target.SortLocator() < b.Target.SortLocator()
		}
		return a.Target.Fact < b.Target.Fact
	})
}

// fileInfo 是单个受管文件的读取结果：正常时 content 有效；
// 被阻止时 code/hint 记录原因，不返回硬错误，让其它槽位继续求值。
type fileInfo struct {
	content []byte
	code    string
	hint    string
}

// engine 是一次求值过程的共享上下文。
type engine struct {
	root         string
	realRoot     string
	cfg          *config.Config
	requireClean bool
	// files 按相对路径缓存文件读取结果，同一文件的多个槽位只读一次。
	files map[string]*fileInfo
	// hashes 只对 drift 文件懒计算，供写入前校验文件未被改动。
	hashes map[string][32]byte
	// dirs 缓存“配置相对目录 -> 解析后的真实目录”。符号链接目录逐目录缓存，
	// 同一目录下的多个文件不会重复做 EvalSymlinks。
	dirs map[string]string
}

// file 返回相对路径对应的文件信息；同一批求值内只读取一次。
func (e *engine) file(rel string) (*fileInfo, error) {
	if fi, ok := e.files[rel]; ok {
		return fi, nil
	}
	fi, err := e.read(rel)
	if err != nil {
		return nil, err
	}
	e.files[rel] = fi
	return fi, nil
}

// read 解析并读取一个受管文件，依次做路径安全、文件类型、大小与保护检查。
// 被阻止的情况返回带 code/hint 的 fileInfo，而不是硬错误。
func (e *engine) read(rel string) (*fileInfo, error) {
	abs, code, hint := e.resolve(rel)
	if code != "" {
		return &fileInfo{code: code, hint: hint}, nil
	}
	f, err := os.Open(abs)
	if err != nil {
		// 文件不存在属于槽位级 blocked，而不是本工具的 I/O 错误。
		if os.IsNotExist(err) {
			return &fileInfo{code: errs.BlockMissing, hint: "目标文件不存在"}, nil
		}
		return nil, errs.New(errs.EIO, "读取 %s 失败: %v", rel, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, errs.New(errs.EIO, "读取 %s 失败: %v", rel, err)
	}
	// 目录、设备、管道等一律按 protected 处理，避免对特殊文件做定位与改写。
	if !st.Mode().IsRegular() {
		return &fileInfo{code: errs.BlockProtected, hint: "目标不是普通文件"}, nil
	}
	// 先看 stat 大小，避免为超大文件分配缓冲；读取时再用 LimitReader 兜底，
	// 防止 stat 与读取之间文件被写大。
	if st.Size() > MaxFileBytes {
		return &fileInfo{code: errs.BlockTooLarge, hint: tooLargeHint()}, nil
	}
	content, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, errs.New(errs.EIO, "读取 %s 失败: %v", rel, err)
	}
	if len(content) > MaxFileBytes {
		return &fileInfo{code: errs.BlockTooLarge, hint: tooLargeHint()}, nil
	}
	if code, hint := protection(rel, content); code != "" {
		return &fileInfo{code: code, hint: hint}, nil
	}
	return &fileInfo{content: content}, nil
}

// tooLargeHint 返回文件超过大小限制时的统一提示。
func tooLargeHint() string {
	return fmt.Sprintf("文件超过 %d 字节上限", MaxFileBytes)
}

// resolve 把配置中的相对路径解析为仓库内的真实路径。
//
// 目录级符号链接通过 resolveDir 逐目录缓存解析结果；文件本身的符号链接
// 逐个解析，并统一检查解析结果没有逃逸出仓库根（防止改写仓库外的文件）。
func (e *engine) resolve(rel string) (abs, code, hint string) {
	dir := path.Dir(rel)
	realDir := e.realRoot
	if dir != "." {
		// 仅当有父目录时才需要解析；仓库根已由 realRoot 给出。
		var c, h string
		if realDir, c, h = e.resolveDir(dir); c != "" {
			return "", c, h
		}
	}
	abs = filepath.Join(realDir, path.Base(rel))
	fi, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", errs.BlockMissing, "目标文件不存在"
		}
		return "", errs.BlockProtected, "无法读取目标路径"
	}
	// 文件本身是符号链接：解析真实路径后再做逃逸检查。
	if fi.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return "", errs.BlockProtected, "无法解析符号链接"
		}
		if !within(e.realRoot, real) {
			return "", errs.BlockProtected, "符号链接逃逸出仓库根"
		}
		abs = real
	}
	return abs, "", ""
}

// resolveDir 逐目录解析 relDir 中的符号链接，并缓存每个前缀的解析结果。
//
// 缓存以“配置相对前缀”为 key，因此同一目录下的多个文件只解析一次；
// 任一中间目录逃逸出仓库根都立即按 protected 失败。
func (e *engine) resolveDir(relDir string) (string, string, string) {
	if cached, ok := e.dirs[relDir]; ok {
		return cached, "", ""
	}
	cur := e.realRoot
	prefix := ""
	for _, comp := range strings.Split(relDir, "/") {
		if prefix == "" {
			prefix = comp
		} else {
			prefix = prefix + "/" + comp
		}
		// 前缀命中缓存：直接跳到已解析的真实目录，继续处理剩余分量。
		if cached, ok := e.dirs[prefix]; ok {
			cur = cached
			continue
		}
		cur = filepath.Join(cur, comp)
		fi, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return "", errs.BlockMissing, "目标文件不存在"
			}
			return "", errs.BlockProtected, "无法读取目标路径"
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", errs.BlockProtected, "无法解析符号链接"
			}
			if !within(e.realRoot, real) {
				return "", errs.BlockProtected, "符号链接逃逸出仓库根"
			}
			cur = real
		} else if !fi.IsDir() {
			return "", errs.BlockMissing, "目标文件不存在"
		}
		e.dirs[prefix] = cur
	}
	return cur, "", ""
}

// within 报告 p 是否位于 root 之内（含 root 自身，不含经 ".." 逃逸的路径）。
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// evaluate 求值单个目标：读取文件、定位区间、比较取值并判定状态。
func (e *engine) evaluate(t model.Target) (model.Slot, error) {
	// pattern 会整体覆盖命中区间，标记为有损，报告中需要提示用户。
	slot := model.Slot{Target: t, Lossy: t.Format == model.FormatPattern}
	fi, err := e.file(t.File)
	if err != nil {
		return slot, err
	}
	if fi.code != "" {
		slot.State = model.StateBlocked
		slot.Code = fi.code
		slot.Hint = fi.hint
		return slot, nil
	}
	// 定位失败分两类：missing/ambiguous 映射为 blocked；其它才是内部错误。
	spans, err := locate.Locate(fi.content, t)
	if err != nil {
		var le *locate.Error
		if errors.As(err, &le) {
			slot.State = model.StateBlocked
			slot.Code = le.Code
			slot.Hint = le.Msg
			return slot, nil
		}
		return slot, err
	}
	value := e.cfg.Facts[t.Fact]
	equal := true
	// marker 值允许首尾空白，比较时先 trim；raw 编码的其它格式必须逐字节一致。
	trim := t.Format == model.FormatMarker
	for _, sp := range spans {
		if !matchValue(fi.content[sp.Start:sp.End], value, t.EncodeKind(), trim) {
			equal = false
			break
		}
	}
	from := fi.content[spans[0].Start:spans[0].End]
	slot.Spans = spans
	slot.From = string(from)
	slot.State = model.StateOK
	if !equal {
		slot.State = model.StateDrift
		slot.To = string(encodeValue(value, from, t.EncodeKind()))
		// --require-clean 下再与 HEAD 基线比较：人工改过的区间不允许被覆盖。
		if e.requireClean && e.isTampered(fi.content, spans, t) {
			slot.State = model.StateBlocked
			slot.Code = errs.BlockTampered
			slot.Hint = "受管区间自 HEAD 后已被修改"
		}
	}
	if slot.State == model.StateDrift {
		// 哈希只有写入方需要，并且只对 drift 文件懒计算，避免为无变化的文件付费。
		if _, ok := e.hashes[t.File]; !ok {
			e.hashes[t.File] = sha256.Sum256(fi.content)
		}
	}
	return slot, nil
}

// isTampered 判断受管区间自 HEAD 之后是否被手工修改。
//
// 未跟踪（不在 HEAD 中）的文件没有基线，视为干净；基线定位失败或区间数量
// 发生变化都按“已篡改”处理（宁可阻止，也不覆盖用户内容）。
func (e *engine) isTampered(content []byte, spans []model.Span, t model.Target) bool {
	baseline, tracked := vcs.ShowHEAD(e.root, t.File)
	if !tracked {
		return false
	}
	baseSpans, err := locate.Locate(baseline, t)
	if err != nil || len(baseSpans) != len(spans) {
		return true
	}
	trim := t.Format == model.FormatMarker
	for i := range spans {
		cur := tokenKey(content[spans[i].Start:spans[i].End], t.EncodeKind(), trim)
		base := tokenKey(baseline[baseSpans[i].Start:baseSpans[i].End], t.EncodeKind(), trim)
		if cur != base {
			return true
		}
	}
	return false
}

// matchValue 报告原始 token 是否等于事实值。
func matchValue(raw []byte, v model.Value, encode string, trim bool) bool {
	s := bytes.TrimSpace(raw)
	switch v.Kind {
	case model.KindString:
		if encode == model.EncodeJSON {
			if len(s) < 2 || (s[0] != '"' && s[0] != '\'') {
				return false
			}
			text, ok := decodeJSONString(s)
			return ok && text == v.Str
		}
		if trim {
			return string(s) == v.Str
		}
		return string(raw) == v.Str
	case model.KindNumber:
		if encode == model.EncodeJSON && len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
			return false
		}
		if bytesEqualString(s, v.Num) {
			return true
		}
		// 数字先比字面量，再退化为精确有理数比较（容忍 1e2 与 100 等等价写法）。
		a, ok := model.ParseNumber(string(s))
		b, ok2 := model.ParseNumber(v.Num)
		return ok && ok2 && a.Cmp(b) == 0
	default:
		lit := strconv.FormatBool(v.Bool)
		if encode == model.EncodeJSON || trim {
			return string(s) == lit
		}
		return string(raw) == lit
	}
}

// bytesEqualString 在不分配内存的前提下比较字节切片与字符串。
func bytesEqualString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range b {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// encodeValue 把一个事实值渲染到目标区间，遵循 encode 设置并沿用样本的引号风格。
func encodeValue(v model.Value, sample []byte, encode string) []byte {
	if encode != model.EncodeJSON {
		return []byte(v.RawLiteral())
	}
	switch v.Kind {
	case model.KindString:
		return jsonQuote(v.Str, quoteOf(sample))
	case model.KindNumber:
		return []byte(v.Num)
	default:
		return []byte(strconv.FormatBool(v.Bool))
	}
}

// quoteOf 从样本值推断引号风格，沿用文件中已有的单/双引号，减少无谓 diff。
func quoteOf(sample []byte) byte {
	s := bytes.TrimSpace(sample)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[0]
	}
	return '"'
}

// jsonQuote 用指定引号把字符串编码为 JSON 字符串字面量（含控制字符转义）。
func jsonQuote(s string, q byte) []byte {
	var b bytes.Buffer
	b.WriteByte(q)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\' || ch == q:
			b.WriteByte('\\')
			b.WriteByte(ch)
		case ch == '\n':
			b.WriteString(`\n`)
		case ch == '\r':
			b.WriteString(`\r`)
		case ch == '\t':
			b.WriteString(`\t`)
		case ch == '\b':
			b.WriteString(`\b`)
		case ch == '\f':
			b.WriteString(`\f`)
		case ch < 0x20:
			fmt.Fprintf(&b, `\u%04x`, ch)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte(q)
	return b.Bytes()
}

// decodeJSONString 解码目标文件中的 JSON 字符串 token（支持单/双引号）。
func decodeJSONString(s []byte) (string, bool) {
	if len(s) < 2 {
		return "", false
	}
	q := s[0]
	if s[len(s)-1] != q {
		return "", false
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		ch := s[i]
		if ch != '\\' {
			b.WriteByte(ch)
			continue
		}
		i++
		if i >= len(s)-1 {
			return "", false
		}
		switch esc := s[i]; esc {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 >= len(s) {
				return "", false
			}
			var r rune
			for k := i + 1; k <= i+4; k++ {
				d := hexVal(s[k])
				if d < 0 {
					return "", false
				}
				r = r*16 + rune(d)
			}
			b.WriteRune(r)
			i += 4
		default:
			b.WriteByte(esc)
		}
	}
	return b.String(), true
}

// hexVal 返回十六进制字符的数值；非法字符返回 -1。
func hexVal(ch byte) int {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0')
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10
	}
	return -1
}

var (
	// lockFiles 是包管理器生成的锁文件，一律受保护。
	lockFiles = map[string]bool{
		"package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true, "poetry.lock": true,
		"Pipfile.lock": true, "uv.lock": true, "Cargo.lock": true, "go.sum": true,
		"composer.lock": true, "Gemfile.lock": true,
	}
	// dependencyDirs 是依赖安装目录，内容由包管理器管理，不应手改。
	dependencyDirs = map[string]bool{"node_modules": true, "vendor": true, ".venv": true, "Pods": true, "third_party": true}
	// 版本库元数据目录（VCS metadata）绝不允许被 sync 改写。
	vcsDirs = map[string]bool{".git": true, ".hg": true, ".svn": true}
	// generatedMarks 是常见“生成物”标记，出现在文件前几行时拒绝改写。
	generatedMarks = []string{"@generated", "DO NOT EDIT", "Code generated by", "此文件由"}
)

// protection 返回“该文件绝不能改写”的原因码与提示；可安全改写时返回空串。
//
// 保护分四层：文件名（锁文件）、路径分量（版本库元数据/依赖目录）、
// 内容特征（生成物标记/二进制 NUL/非 UTF-8），任何一层命中都按 blocked 处理。
func protection(rel string, content []byte) (string, string) {
	if lockFiles[path.Base(rel)] {
		return errs.BlockProtected, "受保护文件（锁文件）"
	}
	for _, part := range strings.Split(rel, "/") {
		if vcsDirs[part] {
			return errs.BlockProtected, "受保护文件（版本库元数据）"
		}
		if dependencyDirs[part] {
			return errs.BlockProtected, "受保护文件（依赖目录）"
		}
	}
	// 生成物改写会在下次生成时被覆盖；前 5 行足以识别常见生成标记。
	head := firstLines(content, 5)
	for _, mark := range generatedMarks {
		if bytes.Contains(head, []byte(mark)) {
			return errs.BlockProtected, "受保护文件（生成物）"
		}
	}
	binary := content
	if len(binary) > 8192 {
		binary = binary[:8192]
	}
	// 前 8 KiB 出现 NUL 字节即视为二进制文件。
	if bytes.IndexByte(binary, 0) >= 0 {
		return errs.BlockProtected, "受保护文件（二进制）"
	}
	// 非 UTF-8 无法保证按字节区间安全改写。
	if !utf8.Valid(content) {
		return errs.BlockEncoding, "文件不是合法 UTF-8"
	}
	return "", ""
}

// firstLines 返回 content 的前 n 行（不足 n 行时返回全部）。
func firstLines(content []byte, n int) []byte {
	idx := 0
	for i := 0; i < n; i++ {
		next := bytes.IndexByte(content[idx:], '\n')
		if next < 0 {
			return content
		}
		idx += next + 1
	}
	return content[:idx]
}

// tokenKey 把原始 token 规范化为可比较的 key，用于与 HEAD 基线比较。
//
// JSON 编码下字符串解码后带 "s:" 前缀、数字化为有理数带 "n:" 前缀，
// 其余字面量带 "l:"；raw 编码则保留原始字节（marker 值先 trim），
// 这样等价写法（如不同引号、1e2 与 100）不会被误判为人工修改。
func tokenKey(raw []byte, encode string, trim bool) string {
	s := bytes.TrimSpace(raw)
	if encode == model.EncodeJSON {
		if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') {
			if text, ok := decodeJSONString(s); ok {
				return "s:" + text
			}
		}
		if n, ok := model.ParseNumber(string(s)); ok {
			return "n:" + n.RatString()
		}
		return "l:" + string(s)
	}
	if trim {
		s = bytes.TrimSpace(raw)
	}
	return "r:" + string(s)
}
