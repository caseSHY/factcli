// 本文件负责目标文件的路径解析、符号链接边界检查与一次打开读取。
package check

import (
	"fmt"
	"github.com/caseSHY/factcli/internal/errs"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// MaxFileBytes 是工具允许定位的最大文件大小（2 MiB），超出按 too_large 阻止。
const MaxFileBytes = 2 << 20

// fileInfo 是单个受管文件的读取结果：正常时 content 有效；
// 被阻止时 code/hint 记录原因，不返回硬错误，让其它槽位继续求值。
type fileInfo struct {
	content []byte
	code    string
	hint    string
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
