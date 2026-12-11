package cli_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"facts/internal/cli"
	buildversion "facts/internal/version"
)

var testVersion = buildversion.Version

func TestGolden(t *testing.T) {
	cases, err := filepath.Glob("../../testdata/*")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, dir := range cases {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "cmd")); err != nil {
			continue
		}
		found++
		t.Run(filepath.Base(dir), func(t *testing.T) { runGolden(t, dir) })
	}
	if found == 0 {
		t.Fatal("no golden cases found")
	}
}

func runGolden(t *testing.T, caseDir string) {
	input := filepath.Join(caseDir, "input")
	if _, err := os.Stat(input); err != nil {
		t.Fatalf("missing input/: %v", err)
	}
	work := t.TempDir()
	if err := copyTree(input, work); err != nil {
		t.Fatalf("copy input: %v", err)
	}
	git := dirExists(filepath.Join(caseDir, "git"))
	if git {
		gitInitCommit(t, work)
	}
	if pre := filepath.Join(caseDir, "pre"); dirExists(pre) {
		if err := copyTree(pre, work); err != nil {
			t.Fatalf("copy pre: %v", err)
		}
	}
	args := splitCommand(readFile(t, filepath.Join(caseDir, "cmd")))
	stdout, stderr, code := runIn(work, args...)
	wantExit, err := strconv.Atoi(strings.TrimSpace(readFile(t, filepath.Join(caseDir, "want.exit"))))
	if err != nil {
		t.Fatalf("want.exit: %v", err)
	}
	debug := ""
	if git {
		debug = "\ngit state:\n" + gitState(work)
	}
	if code != wantExit {
		t.Fatalf("exit = %d, want %d\nstdout:\n%s\nstderr:\n%s%s", code, wantExit, stdout, stderr, debug)
	}
	wantFile(t, filepath.Join(caseDir, "want.stdout"), stdout, stderr, debug)
	wantFile(t, filepath.Join(caseDir, "want.stderr"), stderr, stderr, debug)
	want := filepath.Join(caseDir, "want")
	switch {
	case dirExists(want):
		compareTrees(t, work, want)
	case !git && !dirExists(filepath.Join(caseDir, "pre")):
		compareTrees(t, work, input)
	}
}

func wantFile(t *testing.T, path, got, stderr, debug string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		if strings.TrimSpace(got) != "" {
			t.Fatalf("expected empty output, got:\n%s\nstderr:\n%s%s", got, stderr, debug)
		}
		return
	}
	want := strings.TrimSpace(readFile(t, path))
	got = strings.TrimSpace(got)
	if got != want {
		t.Fatalf("output mismatch\nwant:\n%s\n\ngot:\n%s\n\nstderr:\n%s%s", want, got, stderr, debug)
	}
}

// gitState summarizes the git repository in dir for failure diagnostics.
func gitState(dir string) string {
	var b strings.Builder
	for _, args := range [][]string{{"log", "--oneline", "-3"}, {"status", "--short"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		fmt.Fprintf(&b, "$ git %s (err=%v)\n%s\n", strings.Join(args, " "), err, out)
	}
	return b.String()
}

func runIn(dir string, args ...string) (stdout, stderr string, code int) {
	old, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.Chdir(old) }()
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	var out, errOut bytes.Buffer
	code = cli.Run(args, testVersion, &out, &errOut)
	return out.String(), errOut.String(), code
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		out := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		return os.WriteFile(out, data, info.Mode().Perm())
	})
}

func treeHashes(root string) (map[string][32]byte, error) {
	out := map[string][32]byte{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." || info.IsDir() {
			return nil
		}
		if strings.HasPrefix(rel, ".git"+string(filepath.Separator)) || rel == ".git" {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sha256.Sum256(data)
		return nil
	})
	return out, err
}

func compareTrees(t *testing.T, gotRoot, wantRoot string) {
	t.Helper()
	got, err := treeHashes(gotRoot)
	if err != nil {
		t.Fatalf("walk got tree: %v", err)
	}
	want, err := treeHashes(wantRoot)
	if err != nil {
		t.Fatalf("walk want tree: %v", err)
	}
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Fatalf("missing file after run: %s", name)
		}
		if g != w {
			gb, _ := os.ReadFile(filepath.Join(gotRoot, filepath.FromSlash(name)))
			wb, _ := os.ReadFile(filepath.Join(wantRoot, filepath.FromSlash(name)))
			t.Fatalf("file %s differs\nwant:\n%q\ngot:\n%q", name, wb, gb)
		}
	}
	var extra []string
	for name := range got {
		if _, ok := want[name]; !ok {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Fatalf("unexpected extra files: %v", extra)
	}
}

func splitCommand(line string) []string {
	var args []string
	var cur strings.Builder
	var quote byte
	has := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
			has = true
		case ch == '\'' || ch == '"':
			quote = ch
			has = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(ch)
			has = true
		}
	}
	if has {
		args = append(args, cur.String())
	}
	return args
}

func gitInitCommit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "golden@example.com"},
		{"config", "user.name", "golden"},
		{"add", "-A"},
		{"commit", "-q", "-m", "golden baseline"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		if err := cmd.Run(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, buf.String())
		}
	}
}

func TestSyncIdempotent(t *testing.T) {
	input := filepath.Join("..", "..", "testdata", "sync_idempotent", "input")
	work := t.TempDir()
	if err := copyTree(input, work); err != nil {
		t.Fatalf("copy: %v", err)
	}
	stdout, stderr, code := runIn(work, "sync")
	if code != 1 {
		t.Fatalf("first sync exit = %d, want 1\n%s%s", code, stdout, stderr)
	}
	first, err := treeHashes(work)
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = runIn(work, "sync")
	if code != 0 {
		t.Fatalf("second sync exit = %d, want 0\n%s%s", code, stdout, stderr)
	}
	if strings.TrimSpace(stdout) != "all consistent" {
		t.Fatalf("second sync stdout = %q", stdout)
	}
	second, err := treeHashes(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatalf("file tree changed on second sync")
	}
	for name, h := range first {
		if second[name] != h {
			t.Fatalf("second sync changed %s", name)
		}
	}
}

func TestDescribeVersionInjection(t *testing.T) {
	stdout, stderr, code := runIn(".", "describe", "--json")
	if code != 0 {
		t.Fatalf("describe exit = %d, stderr = %s", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("describe --json is not JSON: %v\n%s", err, stdout)
	}
	if got["version"] != testVersion {
		t.Fatalf("version = %v, want %s", got["version"], testVersion)
	}
	cfg, ok := got["config"].(map[string]any)
	if !ok {
		t.Fatalf("describe --json missing config capability: %v", got["config"])
	}
	if cfg["default"] != "facts.json5" || cfg["flag"] != "--config" {
		t.Fatalf("config capability = %v", cfg)
	}
	candidates, _ := cfg["candidates"].([]any)
	if len(candidates) != 2 || candidates[0] != "facts.json5" || candidates[1] != "facts.json" {
		t.Fatalf("config candidates = %v", cfg["candidates"])
	}
}

// TestHelpAndVersion 验证全局帮助、版本与未知命令提示。
func TestHelpAndVersion(t *testing.T) {
	out, _, code := runIn(".", "--help")
	if code != 0 || !strings.Contains(out, "用法:") {
		t.Fatalf("--help: code=%d out=%q", code, out)
	}
	out, _, code = runIn(".", "check", "--help")
	if code != 0 || !strings.Contains(out, "命令:") {
		t.Fatalf("check --help: code=%d out=%q", code, out)
	}
	out, _, code = runIn(".", "--version")
	if code != 0 || !strings.Contains(out, buildversion.Version) {
		t.Fatalf("--version: code=%d out=%q", code, out)
	}
	_, errOut, code := runIn(".", "no-such-command")
	if code != 2 || !strings.Contains(errOut, "未知命令") || !strings.Contains(errOut, "--help") {
		t.Fatalf("未知命令: code=%d stderr=%q", code, errOut)
	}
}

// TestSyncAtomicRollback 验证 sync 多文件失败时不会留下部分写入。
func TestSyncAtomicRollback(t *testing.T) {
	work := t.TempDir()
	writeFile := func(rel, data string) {
		t.Helper()
		path := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("facts.json", `{"version":1,"facts":{"v":"1"},"targets":[
		{"fact":"v","file":"a.json","format":"json","path":"v"},
		{"fact":"v","file":"z/data.json","format":"json","path":"v"}]}`)
	writeFile("a.json", `{"v":"0"}`)
	writeFile("z/data.json", `{"v":"0"}`)
	if err := os.Chmod(filepath.Join(work, "z"), 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(filepath.Join(work, "z"), 0o755) }()

	_, stderr, code := runIn(work, "sync")
	if code != 2 {
		t.Fatalf("sync 应失败退出 2，实际 %d，stderr=%s", code, stderr)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "a.json")); string(got) != `{"v":"0"}` {
		t.Fatalf("失败后 a.json 被部分写入: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "z/data.json")); string(got) != `{"v":"0"}` {
		t.Fatalf("失败后 z/data.json 被修改: %q", got)
	}
}

// TestAttachAppendRejectsUnsafeValue 验证 append 前拒绝会破坏标记语法的值。
func TestAttachAppendRejectsUnsafeValue(t *testing.T) {
	work := t.TempDir()
	writeF := func(rel, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(work, rel), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// marker 显式模式下，值里的闭合标记会破坏语法，必须在写入前拒绝。
	writeF("facts.json5", `{version:1, facts:{'app.version': "1[/app.version]2"}, targets:[]}`)
	writeF("run.sh", "#!/bin/sh\necho hi\n")
	_, stderr, code := runIn(work, "attach", "run.sh", "--fact", "app.version", "--format", "marker", "--append")
	if code != 2 || !strings.Contains(stderr, "E_CONFIG") {
		t.Fatalf("不安全值应被拒绝: code=%d stderr=%q", code, stderr)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "run.sh")); string(got) != "#!/bin/sh\necho hi\n" {
		t.Fatalf("失败后目标文件被修改: %q", got)
	}
}

// TestAttachAppendInlineRejectsBrace 验证 inline append 拒绝含 '}' 的值。
func TestAttachAppendInlineRejectsBrace(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "facts.json5"), []byte(`{version:1, facts:{'app.version': "1}2"}, targets:[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runIn(work, "attach", "README.md", "--fact", "app.version", "--append")
	if code != 2 || !strings.Contains(stderr, "E_CONFIG") {
		t.Fatalf("inline 不安全值应被拒绝: code=%d stderr=%q", code, stderr)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "README.md")); string(got) != "# demo\n" {
		t.Fatalf("失败后目标文件被修改: %q", got)
	}
}

// TestVCSMetadataProtected 验证 .git 等版本库元数据目录被 blocked 保护。
func TestVCSMetadataProtected(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".git", "config"), []byte("[core]\nrepositoryformatversion = 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "facts.json5"), []byte(`{version:1, facts:{v:"1"}, targets:[
		{fact:'v', file:'.git/config', format:'pattern', pattern:'repositoryformatversion = *'}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, _, code := runIn(work, "check")
	if code != 2 || !strings.Contains(stdout, "protected") || !strings.Contains(stdout, "版本库元数据") {
		t.Fatalf("VCS 元数据应 blocked protected: code=%d stdout=%q", code, stdout)
	}
}
