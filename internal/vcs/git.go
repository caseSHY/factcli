// Package vcs 为 --require-clean 读取 git 基线。
//
// git 子进程只在本包内直接启动（exec.Command + 参数数组），永远不经过 shell，
// 因此路径中的空格、引号、分号都不会被解释。
package vcs

import (
	"bytes"
	"os/exec"
	"strings"
)

// run 在 root 下执行 git 命令（等价于 git -C root ...），返回 stdout。
// 命令失败时返回 ok=false，调用方按“没有基线/git 不可用”处理。
func run(root string, args ...string) ([]byte, bool) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	return stdout.Bytes(), true
}

// IsRepo 报告 root 是否位于 git 工作树内。
func IsRepo(root string) bool {
	out, ok := run(root, "rev-parse", "--is-inside-work-tree")
	return ok && strings.TrimSpace(string(out)) == "true"
}

// ShowHEAD 返回 rel 在 HEAD 中已提交的内容。
// tracked 为 false 表示文件未被跟踪或不在 HEAD 中，这类文件按干净处理。
func ShowHEAD(root, rel string) (content []byte, tracked bool) {
	out, ok := run(root, "show", "HEAD:"+rel)
	if !ok {
		return nil, false
	}
	return out, true
}
