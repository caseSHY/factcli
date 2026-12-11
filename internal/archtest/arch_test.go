// Package archtest 通过静态分析校验内部包依赖方向，防止工程结构腐化。
//
// 依赖规则（自底向上）：
//
//	model、errs、version 不依赖任何内部包
//	json5、write、vcs 不依赖任何内部包
//	locate 只依赖 errs/json5/model
//	report 只依赖 errs/model
//	config 依赖 errs/json5/locate/model/write
//	check 依赖 config/errs/locate/model/vcs
//	cli 可依赖除 cmd/facts 外的实现包
//	任何包不得依赖 cli 或 cmd/facts
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modulePrefix 是 go.mod 中的模块路径。
const modulePrefix = "facts"

// allowed 定义每个内部包允许依赖的内部包集合（nil 表示不允许任何内部依赖）。
var allowed = map[string]map[string]bool{
	"facts/internal/model":   nil,
	"facts/internal/errs":    nil,
	"facts/internal/version": nil,
	"facts/internal/json5":   nil,
	"facts/internal/write":   nil,
	"facts/internal/vcs":     nil,
	"facts/internal/locate":  set("facts/internal/errs", "facts/internal/json5", "facts/internal/model"),
	"facts/internal/report":  set("facts/internal/errs", "facts/internal/model"),
	"facts/internal/config":  set("facts/internal/errs", "facts/internal/json5", "facts/internal/locate", "facts/internal/model", "facts/internal/write"),
	"facts/internal/check":   set("facts/internal/config", "facts/internal/errs", "facts/internal/locate", "facts/internal/model", "facts/internal/vcs"),
	"facts/internal/cli": set("facts/internal/check", "facts/internal/config", "facts/internal/errs",
		"facts/internal/locate", "facts/internal/model", "facts/internal/report", "facts/internal/vcs", "facts/internal/write"),
	"facts/internal/archtest": nil,
}

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, item := range items {
		m[item] = true
	}
	return m
}

// TestDependencyDirection 扫描所有非测试 Go 文件的 import，校验依赖规则。
func TestDependencyDirection(t *testing.T) {
	root := filepath.Join("..", "..")
	for pkgPath, allow := range allowed {
		dir := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(pkgPath, modulePrefix+"/")))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("读取包目录 %s: %v", dir, err)
		}
		fset := token.NewFileSet()
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("解析 %s: %v", name, err)
			}
			for _, imp := range file.Imports {
				path := strings.Trim(imp.Path.Value, `"`)
				if !strings.HasPrefix(path, modulePrefix+"/") {
					continue
				}
				if !allow[path] {
					t.Errorf("%s 依赖了不允许的内部包 %s（文件 %s）", pkgPath, path, name)
				}
			}
		}
	}
}

// TestNoReverseDependency 校验实现包不会反向依赖 cli 或命令入口。
func TestNoReverseDependency(t *testing.T) {
	root := filepath.Join("..", "..")
	forbidden := []string{"facts/internal/cli", "facts/cmd/facts"}
	err := filepath.Walk(filepath.Join(root, "internal"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, f := range forbidden {
				if p == f {
					t.Errorf("%s 反向依赖了 %s", path, f)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
