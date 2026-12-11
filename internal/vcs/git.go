// Package vcs reads git baselines for --require-clean. The git subprocess is
// only ever started here, directly, without a shell.
package vcs

import (
	"bytes"
	"os/exec"
	"strings"
)

func run(root string, args ...string) ([]byte, bool) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	return stdout.Bytes(), true
}

// IsRepo reports whether root is inside a git work tree.
func IsRepo(root string) bool {
	out, ok := run(root, "rev-parse", "--is-inside-work-tree")
	return ok && strings.TrimSpace(string(out)) == "true"
}

// ShowHEAD returns the committed content of rel. tracked is false when the
// file is untracked or absent from HEAD; such files are treated as clean.
func ShowHEAD(root, rel string) (content []byte, tracked bool) {
	out, ok := run(root, "show", "HEAD:"+rel)
	if !ok {
		return nil, false
	}
	return out, true
}
