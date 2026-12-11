// Package check 判定每个目标的状态（ok / drift / blocked），从不写文件。
//
// 它负责筛选受管文件、做安全防护（路径逃逸、符号链接、受保护文件、编码）、
// 定位取值并比较；真正的写回由上层（cli + write）完成。
package check

import (
	"crypto/sha256"
	"errors"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/locate"
	"github.com/caseSHY/factcli/internal/model"
)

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

// matchesPath 报告 file 是否匹配任一“路径段前缀”。
//
// 归一化（反斜杠→'/'、path.Clean、去前导 "./"）后，文件必须与前缀完全相等，
// 或位于“前缀 + '/'”之下；这样 --paths app 不会误命中 application.json。
// 空前缀或 "." 表示不过滤。
func matchesPath(file string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	file = normalizeMatchPath(file)
	for _, p := range prefixes {
		p = normalizeMatchPath(p)
		if p == "." || p == "" {
			return true
		}
		if file == p || strings.HasPrefix(file, p+"/") {
			return true
		}
	}
	return false
}

// normalizeMatchPath 归一化用于 --paths 匹配的相对路径。
func normalizeMatchPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = path.Clean(p)
	return strings.TrimPrefix(p, "./")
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
	return newEngine(root, cfg, opts.RequireClean).run(targets)
}

// newEngine 构造一次求值上下文：缓存文件、哈希与目录解析结果，避免重复读盘。
func newEngine(root string, cfg *config.Config, requireClean bool) *engine {
	// 先解析仓库根的真实路径：后续所有“符号链接是否逃逸”的判断都以它为基准。
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	return &engine{
		root: root, realRoot: realRoot, cfg: cfg, requireClean: requireClean,
		files: map[string]*fileInfo{}, hashes: map[string][32]byte{}, dirs: map[string]string{},
	}
}

// run 执行实际求值；对外只通过 RunTargets 使用，内部测试可直接检查缓存释放。
func (e *engine) run(targets []model.Target) (*Result, error) {
	res := &Result{Hashes: e.hashes, Slots: make([]model.Slot, 0, len(targets))}

	// 按文件分组处理：同一文件只读取一次，处理完立即释放文件内容。
	// 这样空间复杂度从 O(所有受管文件总大小) 降为 O(单个最大文件 + Slot 数)。
	order := make([]string, 0, len(targets))
	groups := make(map[string][]int, len(targets))
	for i := range targets {
		file := targets[i].File
		if _, ok := groups[file]; !ok {
			order = append(order, file)
		}
		// 只存下标，避免为每个 Target 再复制一份结构体。
		groups[file] = append(groups[file], i)
	}
	for _, rel := range order {
		fi, err := e.file(rel)
		if err != nil {
			return nil, err
		}
		for _, idx := range groups[rel] {
			slot, err := e.evaluateFile(fi, targets[idx])
			if err != nil {
				return nil, err
			}
			res.Slots = append(res.Slots, slot)
		}
		// 及时释放文件内容，避免大仓库全量 check 时内存随受管文件总量增长。
		delete(e.files, rel)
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

// evaluate 求值单个目标：读取文件、定位区间、比较取值并判定状态。
func (e *engine) evaluateFile(fi *fileInfo, t model.Target) (model.Slot, error) {
	// pattern 会整体覆盖命中区间，标记为有损，报告中需要提示用户。
	slot := model.Slot{Target: t, Lossy: t.Format == model.FormatPattern}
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
	// inline 值允许首尾空白，比较时先 trim；raw 编码的其它格式必须逐字节一致。
	trim := t.Format == model.FormatInline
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
