package tmplup

import (
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// ApplyOptions 应用选项：DryRun = 全量计算+报告+零写盘。
type ApplyOptions struct {
	DryRun bool
	Out    io.Writer
}

// ApplyResult 应用结果（报告与恢复链输入）。
type ApplyResult struct {
	Received     []string // 真实写入的路径（机械替换/新增/合并——内容未变的不计入）
	Deleted      []string // 删除传播的路径
	RegenModules []string // 应用后模块树实况（regen 依据）
	DepChanges   []string // 依赖版本变化「path: old → new」明细
}

// backupDirName 备份目录（.mooth/upgrade/backup，仓根相对）：收进 .mooth/
// 后由 upgrade/.gitignore 整目录忽略；modules/ 之外防清单重扫误纳的先例
// 不变。
const backupDirName = moothpaths.BackupDir

// backupTreeDir 备份目录里放升级前文件镜像的子目录。镜像不直接放在备份
// 目录根下：根下的 .gitignore 是备份目录自己的（内容 *，让整个目录不出
// 现在 git status 里），仓根同名文件的备份不能与它相撞。
const backupTreeDir = "tree"

// configFile 使用者的配置文件（仓内斜杠相对路径）。升级只在它末尾追加
// 配置段；它含数据库口令等密钥，不进备份，回放的追加靠截回原长度撤销。
const configFile = "storage/config/config.toml"

// Apply 受守护应用：按分类决策写盘（接收替换/删除传播，其余动作不动）
// → go.mod require 并集 → 清单重生成。备份与恢复链在调用方（编排层
// 先备份、失败恢复）。
func Apply(repoRoot, upstreamDir string, cls Classification, opts ApplyOptions) (ApplyResult, error) {
	res := ApplyResult{}
	if opts.DryRun {
		for _, d := range cls.Decisions {
			switch d.Action {
			case ActReceive:
				res.Received = append(res.Received, d.Path)
			case ActDelete:
				res.Deleted = append(res.Deleted, d.Path)
			}
		}
		modChanges, err := dryRunGoMod(repoRoot, upstreamDir)
		if err == nil {
			res.DepChanges = modChanges
		}
		res.RegenModules = scanModules(repoRoot)
		return res, nil
	}

	for _, d := range cls.Decisions {
		switch d.Action {
		case ActReceive:
			src := filepath.Join(upstreamDir, filepath.FromSlash(d.Path))
			if err := copyFile(src, filepath.Join(repoRoot, filepath.FromSlash(d.Path))); err != nil {
				return res, err
			}
			res.Received = append(res.Received, d.Path)
		case ActMerged:
			// 三方合并已在判脏出路阶段写盘（内容=合并结果，冲突标记在内）——
			// 此处不覆盖，仅计入收件（报告与恢复清单）
			res.Received = append(res.Received, d.Path)
		case ActDelete:
			if err := os.Remove(filepath.Join(repoRoot, filepath.FromSlash(d.Path))); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, d.Path)
		}
	}

	depChanges, err := MergeGoMod(repoRoot, upstreamDir)
	if err != nil {
		return res, err
	}
	res.DepChanges = depChanges

	if err := RegenManifest(repoRoot); err != nil {
		return res, err
	}
	res.RegenModules = scanModules(repoRoot)
	return res, nil
}

// copyFile 拷贝单文件（含目录创建）。
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("读上游文件 %s 失败: %w", src, err)
	}
	return os.WriteFile(dst, data, 0o644)
}

// scanModules 扫描 modules/ 下目录名（清单重生成后的模块实况）。
func scanModules(repoRoot string) []string {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "modules"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// BackupTree 备份受影响文件到 .mooth/upgrade/backup/tree/（镜像原样，恢复
// 链的基准）。使用者的配置文件不入备份：它含数据库口令等密钥，不落
// 副本——配置回放追加的段靠截回原长度撤销（见 RestoreTree）。upgrade/
// 与 backup/ 两级各带内容为 * 的 .gitignore，整棵目录不出现在 git status
// 里。
func BackupTree(repoRoot string, paths []string) (string, error) {
	// upgrade/.gitignore 先于备份目录建立：.mooth/upgrade/ 里一有内容就不会
	// 被 git 列出（旧落点残留目录的豁免留给工作树闸）
	if err := moothpaths.EnsureIgnoredDir(repoRoot, moothpaths.UpgradeDir); err != nil {
		return "", err
	}
	backupDir := filepath.Join(repoRoot, backupDirName)
	treeDir := filepath.Join(backupDir, backupTreeDir)
	if err := os.RemoveAll(backupDir); err != nil {
		return "", err
	}
	// .gitignore 先于备份文件写入：目录里一有内容就不会被 git 列出
	if err := os.MkdirAll(treeDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(backupDir, ".gitignore"), []byte("*"), 0o644); err != nil {
		return "", err
	}
	for _, p := range paths {
		if p == configFile {
			continue
		}
		src := filepath.Join(repoRoot, filepath.FromSlash(p))
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		dst := filepath.Join(treeDir, filepath.FromSlash(p))
		if err := copyFile(src, dst); err != nil {
			return "", err
		}
	}
	return backupDir, nil
}

// walkBackup 遍历备份镜像里的文件：rel 是文件在仓内的路径（斜杠相对），
// path 是它在备份目录里的实际位置。
func walkBackup(backupDir string, fn func(rel, path string) error) error {
	treeDir := filepath.Join(backupDir, backupTreeDir)
	return filepath.Walk(treeDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(treeDir, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), path)
	})
}

// RestoreTree 恢复备份：镜像逐文件拷回 + 升级新增（received）中不在镜像
// 里的删除 + 配置文件截回追加前的长度——树回到升级前形态（逐文件精确
// 恢复，非「大致还原」）。三步互不阻断：一个文件拷不回去，其余文件照常
// 拷回，删除与截回照常执行；各处的失败合并报出。
func RestoreTree(repoRoot, backupDir string, received []string, appends []ConfigAppend) error {
	var errs []error
	// 1. 镜像拷回，顺带记下哪些路径有备份。单个文件拷不回去不中断其余
	// 文件——能恢复的尽量恢复。
	inBackup := map[string]bool{}
	walkErr := walkBackup(backupDir, func(rel, path string) error {
		inBackup[rel] = true
		if err := copyFile(path, filepath.Join(repoRoot, filepath.FromSlash(rel))); err != nil {
			errs = append(errs, fmt.Errorf("拷回 %s 失败: %w", rel, err))
		}
		return nil
	})
	// 2. 删升级新增且没有备份的文件。备份清单读不完整时无从判断哪些文件
	// 真的没有备份——不删，交人工核对。配置文件与备份对称（BackupTree 不
	// 备份它）：它只在末尾追加过，按「没有备份」删掉就丢了使用者的配置。
	if walkErr != nil {
		errs = append(errs, fmt.Errorf("读取备份失败: %w", walkErr))
	} else {
		for _, p := range received {
			if p == configFile || inBackup[p] {
				continue
			}
			if err := os.Remove(filepath.Join(repoRoot, filepath.FromSlash(p))); err != nil && !os.IsNotExist(err) {
				errs = append(errs, fmt.Errorf("删除升级新增的文件 %s 失败: %w", p, err))
			}
		}
	}
	// 3. 配置文件截回回放追加前（先核对保留前缀摘要，见 restoreConfigAppend）
	for _, a := range appends {
		if err := restoreConfigAppend(repoRoot, a); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// restoreConfigAppend 单个配置追加记录的撤销：核对保留前缀摘要一致后截回
// 原长度。追加只发生在文件末尾，保留前缀与追加前不符说明升级期间文件还被
// 改过——截回只会截出一份内容错位的文件，宁可不撤销、报错交人工核对；
// 文件已不在盘上时单独措辞（追加的段随文件消失，没有「末尾仍带」可言）。
func restoreConfigAppend(repoRoot string, a ConfigAppend) error {
	path := filepath.Join(repoRoot, filepath.FromSlash(a.Name))
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("配置文件 %s 已不在盘上（升级期间被删除），无需截回；如需该文件请从上游模板或备份恢复", a.Name)
	}
	if err != nil {
		return configNotTruncated(a, err)
	}
	if a.PrefixSum != 0 && int64(len(data)) >= a.OriginalLen && fnv64a(data[:a.OriginalLen]) != a.PrefixSum {
		return fmt.Errorf("配置文件 %s 追加位置之前的内容与追加前摘要不符（升级期间还被改过？），不截回——请人工核对文件末尾是否残留本次升级追加的配置段", a.Name)
	}
	if err := truncateTo(path, a.OriginalLen); err != nil {
		return configNotTruncated(a, err)
	}
	return nil
}

// fnv64a 内容的 FNV-1a 64 位摘要（内存摘要，不落盘）。
func fnv64a(data []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(data)
	return h.Sum64()
}

// configNotTruncated 配置文件没能截回时的错误。配置文件没有备份副本，
// 追加的配置段是否还留在文件末尾只能在这里说明——写明文件与追加前的
// 长度，方便手工截回或核对。
func configNotTruncated(a ConfigAppend, cause error) error {
	if errors.Is(cause, errConfigShrunk) {
		return fmt.Errorf("配置文件 %s 未截回（%w），请人工核对文件末尾是否残留本次升级追加的配置段", a.Name, cause)
	}
	return fmt.Errorf("配置文件 %s 截回失败（%w）：末尾仍带本次升级追加的配置段，可手工截回到前 %d 字节", a.Name, cause, a.OriginalLen)
}

// errConfigShrunk 配置文件比追加前还短（升级期间被外部改动）：截回只会
// 补零撑长、破坏内容，这种情况不截。
var errConfigShrunk = errors.New("文件比追加前还短")

// truncateTo 把文件截回到 size。长度与 size 相同时什么都不做——回放没能
// 写进去时文件原样，只读也不该被报成恢复受阻。比 size 还短时不截，返回
// errConfigShrunk，交人工核对。
func truncateTo(path string, size int64) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	switch {
	case info.Size() == size:
		return nil
	case info.Size() < size:
		return fmt.Errorf("%w：当前长度 %d 小于追加前的 %d 字节", errConfigShrunk, info.Size(), size)
	}
	return os.Truncate(path, size)
}

// ConfigAppend 一次配置段追加的留痕：追加到的文件、追加前的长度与保留
// 前缀的内容摘要。摘要只在内存里带着（不落盘）——撤销追加时先核对保留
// 部分与追加前一致，再截回。
type ConfigAppend struct {
	Name        string // 配置文件（仓内斜杠相对路径）
	OriginalLen int64  // 追加前的文件长度
	PrefixSum   uint64 // 追加前内容的 FNV-1a 摘要（零值跳过核对——旧调用方兼容）
}

// ReplayConfigValues 配置值回放：既有段零触碰（人工注释保值——段落级
// 追加而非键级合并），target example 有的段 ours 缺则整段追加默认值；
// 使用者无 config.toml 不创建（gitignore 面，非升级职责）。只在文件末尾
// 追加，并返回追加前的长度——配置文件本身不留备份副本，撤销追加靠
// RestoreTree 截回。写入失败时同样返回：已写进去的部分要靠它截掉。
func ReplayConfigValues(repoRoot, upstreamDir string) ([]ConfigAppend, error) {
	oursPath := filepath.Join(repoRoot, filepath.FromSlash(configFile))
	examplePath := filepath.Join(upstreamDir, "storage", "config", "config.example.toml")
	oursData, err := os.ReadFile(oursPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	exampleData, err := os.ReadFile(examplePath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	oursSections := sectionNames(string(oursData))
	var add []string
	for _, sec := range sectionBlocks(string(exampleData)) {
		if !oursSections[sec.name] {
			add = append(add, sec.body)
		}
	}
	if len(add) == 0 {
		return nil, nil
	}
	appends := []ConfigAppend{{Name: configFile, OriginalLen: int64(len(oursData)), PrefixSum: fnv64a(oursData)}}
	f, err := os.OpenFile(oursPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return appends, fmt.Errorf("打开配置文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()
	text := "\n" + strings.Join(add, "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if _, err := f.WriteString(text); err != nil {
		return appends, fmt.Errorf("写配置文件失败: %w", err)
	}
	return appends, nil
}

// section 段名与段体（含标题行到下一段前的全部内容）。
type section struct {
	name string
	body string
	ok   bool
}

// sectionBlocks 解析 TOML 文本的段块序列（行级 [name] 标题扫描）。
func sectionBlocks(src string) []section {
	var secs []section
	cur := section{ok: false}
	var body []string
	flush := func() {
		if cur.ok {
			secs = append(secs, section{cur.name, strings.Join(body, "\n"), true})
		}
	}
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && !strings.HasPrefix(line, "[[") {
			flush()
			cur = section{name: strings.Trim(line, "[]"), ok: true}
			body = []string{raw}
			continue
		}
		if cur.ok {
			body = append(body, raw)
		}
	}
	flush()
	return secs
}

// sectionNames 顶层段名集合。
func sectionNames(src string) map[string]bool {
	out := map[string]bool{}
	for _, sec := range sectionBlocks(src) {
		out[sec.name] = true
	}
	return out
}
