// 本文件负责事实文件路径解析与维护命令的进程锁。
package cli

import (
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/errs"
	"os"
	"path/filepath"
	"time"
)

// resolveRepoFile 解析标准事实文件路径（--config 或向上发现），不读取内容。
func resolveRepoFile(cfgPath string) (string, error) {
	if cfgPath == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", errs.New(errs.EIO, "无法获取当前目录: %v", err)
		}
		found, ok := config.Find(cwd)
		if !ok {
			return "", errs.New(errs.EConfig,
				"未找到 facts 配置文件（%s 或 %s）；请在仓库根创建，或用 --config 指定",
				config.CandidateNames[0], config.CandidateNames[1])
		}
		return found, nil
	}
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		return "", errs.New(errs.EArgs, "--config 路径非法: %v", err)
	}
	// 显式 --config 必须是已存在的文件，提前拦下明显的路径错误。
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		return "", errs.New(errs.EConfig, "配置文件 %s 不存在", cfgPath)
	}
	return abs, nil
}

// loadRepo 供只读命令使用：解析事实文件并读取配置。
func loadRepo(cfgPath string) (root, cfgFile string, cfg *config.Config, err error) {
	cfgFile, err = resolveRepoFile(cfgPath)
	if err != nil {
		return "", "", nil, err
	}
	cfg, err = config.LoadFile(cfgFile)
	if err != nil {
		return "", "", nil, err
	}
	return filepath.Dir(cfgFile), cfgFile, cfg, nil
}

// lockRepoConfig 供维护命令使用：解析 → 加进程锁 → 读取配置。
// 返回值中的 release 必须在命令结束时调用，保证读-改-写期间不被并发覆盖。
func lockRepoConfig(cfgPath string) (root, cfgFile string, cfg *config.Config, release func(), err error) {
	cfgFile, err = resolveRepoFile(cfgPath)
	if err != nil {
		return "", "", nil, nil, err
	}
	lock, err := config.Acquire(cfgFile, 10*time.Second)
	if err != nil {
		return "", "", nil, nil, err
	}
	cfg, err = config.LoadFile(cfgFile)
	if err != nil {
		lock.Release()
		return "", "", nil, nil, err
	}
	return filepath.Dir(cfgFile), cfgFile, cfg, lock.Release, nil
}
