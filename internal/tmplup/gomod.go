package tmplup

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/gomooth/mooth/internal/newmod"
	"golang.org/x/mod/modfile"
)

// MergeGoMod go.mod require 并集：同 path 取 target 版本（上游升级优先，
// 变化记入 DepChanges 供报告呈现）、使用者独有保留、上游新增并入；
// replace 保留使用者侧（不引入上游 replace）；module 名保留使用者。
func MergeGoMod(repoRoot, upstreamDir string) ([]string, error) {
	oursPath := filepath.Join(repoRoot, "go.mod")
	upPath := filepath.Join(upstreamDir, "go.mod")
	oursData, err := os.ReadFile(oursPath)
	if err != nil {
		return nil, fmt.Errorf("读 go.mod 失败: %w", err)
	}
	upData, err := os.ReadFile(upPath)
	if err != nil {
		return nil, fmt.Errorf("读上游 go.mod 失败: %w", err)
	}
	ours, err := modfile.Parse("go.mod", oursData, nil)
	if err != nil {
		return nil, fmt.Errorf("解析 go.mod 失败: %w", err)
	}
	up, err := modfile.Parse("go.mod", upData, nil)
	if err != nil {
		return nil, fmt.Errorf("解析上游 go.mod 失败: %w", err)
	}

	oursRequire := map[string]*modfile.Require{}
	for _, r := range ours.Require {
		oursRequire[r.Mod.Path] = r
	}
	var depChanges []string
	for _, r := range up.Require {
		if old, ok := oursRequire[r.Mod.Path]; ok {
			if old.Mod.Version != r.Mod.Version {
				depChanges = append(depChanges, fmt.Sprintf("%s: %s → %s", r.Mod.Path, old.Mod.Version, r.Mod.Version))
				old.Mod.Version = r.Mod.Version // 同 path 取 target 版本
			}
			delete(oursRequire, r.Mod.Path)
		} else {
			ours.AddNewRequire(r.Mod.Path, r.Mod.Version, r.Indirect) // 上游新增并入
		}
	}
	// oursRequire 剩余=使用者独有，已在 ours.Require 里原样保留

	// SetRequire 把语义态写回 Syntax（Format 序列化的是 AST——直接改
	// Require 元素的 Version 不会反映到输出）
	ours.SetRequire(ours.Require)
	ours.SortBlocks()
	out := modfile.Format(ours.Syntax)
	sort.Strings(depChanges)
	if err := os.WriteFile(oursPath, out, 0o644); err != nil {
		return nil, fmt.Errorf("写 go.mod 失败: %w", err)
	}
	return depChanges, nil
}

// dryRunGoMod 干跑口径的依赖变化计算（零写盘）。
func dryRunGoMod(repoRoot, upstreamDir string) ([]string, error) {
	oursData, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return nil, err
	}
	upData, err := os.ReadFile(filepath.Join(upstreamDir, "go.mod"))
	if err != nil {
		return nil, err
	}
	ours, err := modfile.Parse("go.mod", oursData, nil)
	if err != nil {
		return nil, err
	}
	up, err := modfile.Parse("go.mod", upData, nil)
	if err != nil {
		return nil, err
	}
	oursRequire := map[string]string{}
	for _, r := range ours.Require {
		oursRequire[r.Mod.Path] = r.Mod.Version
	}
	var changes []string
	for _, r := range up.Require {
		if old, ok := oursRequire[r.Mod.Path]; ok && old != r.Mod.Version {
			changes = append(changes, fmt.Sprintf("%s: %s → %s", r.Mod.Path, old, r.Mod.Version))
		}
	}
	sort.Strings(changes)
	return changes, nil
}

// RegenManifest 清单重生成（薄封装既有实现——升级永不合并清单，
// 模块树实况即权威，双写冲突由此消解）。
func RegenManifest(repoRoot string) error {
	modulesDir := filepath.Join(repoRoot, "modules")
	if _, err := os.Stat(modulesDir); os.IsNotExist(err) {
		return nil // 无 modules/ 目录的目标形态不重生成
	}
	return newmod.RegenManifest(modulesDir)
}
