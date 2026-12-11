package config

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// lockPath 返回事实文件对应的锁文件路径（系统临时目录，按绝对路径哈希命名）。
// 该文件不会污染仓库，也不暴露仓库绝对路径。
func lockPath(cfgPath string) string {
	sum := sha256.Sum256([]byte(cfgPath))
	return filepath.Join(os.TempDir(), "factcli-"+hex.EncodeToString(sum[:8])+".lock")
}
