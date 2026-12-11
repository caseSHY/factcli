// Package check decides the state of every target. It never writes files.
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

// MaxFileBytes is the largest file the tool will locate into (2 MiB).
const MaxFileBytes = 2 << 20

// Options narrows which targets are evaluated.
type Options struct {
	Paths        []string // file path prefixes, '/'-normalized
	Facts        []string // exact fact keys
	RequireClean bool     // treat manual edits after HEAD as blocked: tampered
}

// Result is a deterministic set of slots plus the hashes of the files read.
type Result struct {
	Slots  []model.Slot
	Hashes map[string][32]byte
}

// Counts returns the number of slots per state.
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

// ExitCode maps the result to the CLI exit code: blocked > drift > ok.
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

// Run evaluates every target selected by opts.
func Run(root string, cfg *config.Config, opts Options) (*Result, error) {
	return RunTargets(root, cfg, filterTargets(cfg.Targets, opts), opts)
}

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

// RunTargets evaluates an explicit target set (used by attach prechecks).
func RunTargets(root string, cfg *config.Config, targets []model.Target, opts Options) (*Result, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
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

type fileInfo struct {
	content []byte
	code    string
	hint    string
}

type engine struct {
	root         string
	realRoot     string
	cfg          *config.Config
	requireClean bool
	files        map[string]*fileInfo
	hashes       map[string][32]byte
	dirs         map[string]string // config-relative dir -> resolved real dir
}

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

func (e *engine) read(rel string) (*fileInfo, error) {
	abs, code, hint := e.resolve(rel)
	if code != "" {
		return &fileInfo{code: code, hint: hint}, nil
	}
	f, err := os.Open(abs)
	if err != nil {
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
	if !st.Mode().IsRegular() {
		return &fileInfo{code: errs.BlockProtected, hint: "目标不是普通文件"}, nil
	}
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

func tooLargeHint() string {
	return fmt.Sprintf("文件超过 %d 字节上限", MaxFileBytes)
}

// resolve maps a config-relative path to a real path inside the repository.
// Symlinked directories are resolved once and cached; a symlinked file itself
// is resolved per file.
func (e *engine) resolve(rel string) (abs, code, hint string) {
	dir := path.Dir(rel)
	realDir := e.realRoot
	if dir != "." {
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

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func (e *engine) evaluate(t model.Target) (model.Slot, error) {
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
		if e.requireClean && e.isTampered(fi.content, spans, t) {
			slot.State = model.StateBlocked
			slot.Code = errs.BlockTampered
			slot.Hint = "受管区间自 HEAD 后已被修改"
		}
	}
	if slot.State == model.StateDrift {
		// Hashes are only needed by the writer, and only for drift files.
		if _, ok := e.hashes[t.File]; !ok {
			e.hashes[t.File] = sha256.Sum256(fi.content)
		}
	}
	return slot, nil
}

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

// matchValue reports whether a raw token equals a fact value.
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

// bytesEqualString compares bytes and a string without allocating.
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

// encodeValue renders a fact value for a span, honoring encode and quote style.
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

func quoteOf(sample []byte) byte {
	s := bytes.TrimSpace(sample)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[0]
	}
	return '"'
}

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
	lockFiles = map[string]bool{
		"package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true, "poetry.lock": true,
		"Pipfile.lock": true, "uv.lock": true, "Cargo.lock": true, "go.sum": true,
		"composer.lock": true, "Gemfile.lock": true,
	}
	dependencyDirs = map[string]bool{"node_modules": true, "vendor": true, ".venv": true, "Pods": true, "third_party": true}
	generatedMarks = []string{"@generated", "DO NOT EDIT", "Code generated by", "此文件由"}
)

// protection returns a blocked code and hint for files that must not be touched.
func protection(rel string, content []byte) (string, string) {
	if lockFiles[path.Base(rel)] {
		return errs.BlockProtected, "受保护文件（锁文件）"
	}
	for _, part := range strings.Split(rel, "/") {
		if dependencyDirs[part] {
			return errs.BlockProtected, "受保护文件（依赖目录）"
		}
	}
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
	if bytes.IndexByte(binary, 0) >= 0 {
		return errs.BlockProtected, "受保护文件（二进制）"
	}
	if !utf8.Valid(content) {
		return errs.BlockEncoding, "文件不是合法 UTF-8"
	}
	return "", ""
}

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

// tokenKey canonicalizes a raw token for baseline comparison.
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
