package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

// moduleImportRe 清单 import 行中的模块名（"server-api/modules/<name>"）。
var moduleImportRe = regexp.MustCompile(`"server-api/modules/([a-z0-9]+)"`)

var regenManifestCmd = &cobra.Command{
	Use:   "regen-manifest",
	Short: "重生成模块装配清单",
	Long: `扫描 modules/ 下全部 V4 模块，整文件重写 modules/modules.go 清单
（mooth 独占维护，spec §9.9）。

适用场景：清单损坏、手工误编、merge 冲突或历史漂移——幂等，任何时候可安全重跑。
remove-module 删除后清单重生成失败时，本命令即修复入口。

示例:
  mooth regen-manifest

检测到 V3 形态模块（有 Register 函数无 var Module）将硬报错并给出迁移指引。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍（E 波甲）：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		if err := runRegen(newmod.DefaultModulesDir, os.Stdout); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检（E 波乙）：验证重生成清单可编译
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
	},
}

// runRegen regen-manifest 命令主体（可测：输出注入、错误返回）：
// 读旧清单（不存在视为空，首跑场景）→ 重生成 → 读回 → diff 输出。
func runRegen(modulesDir string, out io.Writer) error {
	if _, err := os.ReadDir(modulesDir); err != nil {
		return fmt.Errorf("当前目录读不到 %s（非模板仓根）: %w\n模块清单重生成须在模板仓根目录执行（mooth 不跨目录改模板仓）", modulesDir, err)
	}
	manifestPath := filepath.Join(modulesDir, newmod.ManifestFile)

	old, warn := readOldManifest(manifestPath)
	if warn != nil {
		fmt.Fprintf(out, "⚠️ 旧清单读取失败, diff 按空集合（模块可能全量列为新增）: %v\n", warn)
	}

	if err := newmod.RegenManifest(modulesDir); err != nil {
		return fmt.Errorf("清单重生成失败: %w", err)
	}

	cur, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("读回清单失败: %w", err)
	}
	fmt.Fprintf(out, "✅ 清单已重生成: %s\n", manifestPath)

	added, removed := diffModules(string(old), string(cur))
	if len(added) == 0 && len(removed) == 0 {
		fmt.Fprintln(out, "✅ 清单已是最新（无模块增减）")
		return nil
	}
	for _, name := range added {
		fmt.Fprintf(out, "➕ 新增模块: %s\n", name)
	}
	for _, name := range removed {
		fmt.Fprintf(out, "➖ 移除模块: %s\n", name)
	}
	return nil
}

// readOldManifest 读旧清单：不存在视为首跑（nil, nil）；非不存在类失败
// （权限、路径被目录占位等）返回 warn——调用方输出警告而非静默按空集合。
func readOldManifest(path string) (content []byte, warn error) {
	content, err := os.ReadFile(path)
	if err == nil {
		return content, nil
	}
	if os.IsNotExist(err) {
		return nil, nil // 首跑场景：无旧清单
	}
	return nil, fmt.Errorf("读 %s: %w", path, err)
}

// diffModules 从两份清单文本提取模块名集合做差集（old → cur）：
// added = cur 有 old 无；removed = old 有 cur 无。空串/非清单文本按空集合
// 处理（不 panic，重生成后新增全列 added）。
func diffModules(old, cur string) (added, removed []string) {
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, match := range moduleImportRe.FindAllStringSubmatch(s, -1) {
			m[match[1]] = true
		}
		return m
	}
	oldSet, curSet := set(old), set(cur)
	for name := range curSet {
		if !oldSet[name] {
			added = append(added, name)
		}
	}
	for name := range oldSet {
		if !curSet[name] {
			removed = append(removed, name)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}
