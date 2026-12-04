package tmplup

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ApplyOptions 应用选项：DryRun = 全量计算+报告+零写盘。
type ApplyOptions struct {
	DryRun bool
	Out    io.Writer
}

// ApplyResult 应用结果（报告与恢复链输入）。
type ApplyResult struct {
	Received     []string // 机械替换/新增的路径
	Deleted      []string // 删除传播的路径
	RegenModules []string // 应用后模块树实况（regen 依据）
	DepChanges   []string // 依赖版本变化「path: old → new」明细
}

// backupDirName 备份目录（仓根，对齐升级通道先例：modules/ 之外防清单
// 重扫误纳）。
const backupDirName = ".mooth-upgrade-backup"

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

// BackupTree 备份受影响文件到仓根 .mooth-upgrade-backup/（镜像原样，
// 恢复链的基准）。
func BackupTree(repoRoot string, paths []string) (string, error) {
	backupDir := filepath.Join(repoRoot, backupDirName)
	if err := os.RemoveAll(backupDir); err != nil {
		return "", err
	}
	for _, p := range paths {
		src := filepath.Join(repoRoot, filepath.FromSlash(p))
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		dst := filepath.Join(backupDir, filepath.FromSlash(p))
		if err := copyFile(src, dst); err != nil {
			return "", err
		}
	}
	return backupDir, nil
}

// RestoreTree 恢复备份：镜像逐文件拷回 + 升级新增（received）中不在
// 镜像里的删除——树回到升级前形态（逐文件精确恢复，非「大致还原」）。
func RestoreTree(repoRoot, backupDir string, received []string) error {
	// 1. 删升级新增且无备份的文件
	inBackup := map[string]bool{}
	err := filepath.Walk(backupDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(backupDir, path)
		if err != nil {
			return err
		}
		inBackup[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range received {
		if !inBackup[p] {
			if err := os.Remove(filepath.Join(repoRoot, filepath.FromSlash(p))); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	// 2. 镜像拷回
	return filepath.Walk(backupDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(backupDir, path)
		if err != nil {
			return err
		}
		return copyFile(path, filepath.Join(repoRoot, rel))
	})
}

// ReplayConfigValues 配置值回放：既有段零触碰（人工注释保值——段落级
// 追加而非键级合并），target example 有的段 ours 缺则整段追加默认值；
// 使用者无 config.toml 不创建（gitignore 面，非升级职责）。
func ReplayConfigValues(repoRoot, upstreamDir string) error {
	oursPath := filepath.Join(repoRoot, "storage", "config", "config.toml")
	examplePath := filepath.Join(upstreamDir, "storage", "config", "config.example.toml")
	oursData, err := os.ReadFile(oursPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	exampleData, err := os.ReadFile(examplePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	oursSections := sectionNames(string(oursData))
	var add []string
	for _, sec := range sectionBlocks(string(exampleData)) {
		if !oursSections[sec.name] {
			add = append(add, sec.body)
		}
	}
	if len(add) == 0 {
		return nil
	}
	f, err := os.OpenFile(oursPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开配置文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()
	text := "\n" + strings.Join(add, "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if _, err := f.WriteString(text); err != nil {
		return fmt.Errorf("写配置文件失败: %w", err)
	}
	return nil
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
