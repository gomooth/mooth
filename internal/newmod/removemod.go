package newmod

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// StripModuleConfigSection 清理配置文件的 [modules.<name>] 段（段边界
// 精确：从段声明行到下一个 [ 段前；无段零动作幂等；无文件零动作）。
// remove-module 与升级链共用的单一剥段实现（路径注入口径——升级链带
// Options.ConfigPath，remove-module 走 cwd 相对缺省）。
func StripModuleConfigSection(name, configPath string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 无本地配置零动作
		}
		return fmt.Errorf("读配置文件失败: %w", err)
	}
	src := string(data)
	section := "\n[modules." + name + "]\n"
	idx := strings.Index(src, section)
	if idx < 0 {
		return nil // 无段零动作
	}
	rest := src[idx+len(section):]
	end := strings.Index(rest, "\n[")
	if end < 0 {
		rest = ""
	} else {
		rest = rest[end:]
	}
	if err := os.WriteFile(configPath, []byte(src[:idx]+rest), 0o644); err != nil {
		return fmt.Errorf("写配置文件失败: %w", err)
	}
	return nil
}

// RemoveOptions remove-module 的编排选项。
type RemoveOptions struct {
	// Name 模块名（= modules/ 下目录名）。
	Name string
	// ModulesDir 目标 modules 目录；空串按 DefaultModulesDir。
	ModulesDir string
	// DryRun 预演：只打印将执行的删除与依赖状态，零写入。
	DryRun bool
	// Out 输出目标；nil 缺省 os.Stdout。
	Out io.Writer
}

// RemoveModule 模块退役编排：名字校验（validateName 防路径穿越）→ 存在性
// （ReadDir 精确目录名匹配，防大小写不敏感 FS 上 os.Stat 误判）→ AST 依赖
// 扫描 → 删除树 → 重生成清单。
// 依赖非零：真实执行报错列调用方（先解除引用再退役）；DryRun 只注明
// 「实际执行将拒绝删除」（预演的职责是展示，不是拦截）。
// rm 成功而清单重生成失败时如实报半途态并指路 mooth regen-manifest
// （两命令互为救生索）。
func RemoveModule(opts RemoveOptions) error {
	if err := validateName(opts.Name); err != nil {
		return err
	}

	modulesDir := opts.ModulesDir
	if modulesDir == "" {
		modulesDir = DefaultModulesDir
	}
	absModules, err := filepath.Abs(modulesDir)
	if err != nil {
		return fmt.Errorf("定位模块目录失败: %w", err)
	}
	moduleDir := filepath.Join(absModules, opts.Name)

	// 存在性：ReadDir 精确目录名（os.Stat 在大小写不敏感 FS 会误判存在）。
	entries, err := os.ReadDir(absModules)
	if err != nil {
		return fmt.Errorf("读取模块目录 %s 失败: %w", modulesDir, err)
	}
	exists := false
	var present []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		present = append(present, e.Name())
		if e.Name() == opts.Name {
			exists = true
		}
	}
	if !exists {
		sort.Strings(present)
		return fmt.Errorf("模块 %s 不存在, 现有模块: %s", opts.Name, strings.Join(present, "、"))
	}

	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	// 依赖扫描：rootDir = 模块目录父目录（模板仓根）；modulesDir 显式传 absModules
	//（支持 ModulesDir 覆盖语义，基名非 modules 亦正确）。
	rootDir := filepath.Dir(absModules)
	refs, err := ScanModuleRefs(rootDir, absModules, opts.Name)
	if err != nil {
		return fmt.Errorf("依赖扫描失败: %w", err)
	}

	// 预演：零写入，如实展示依赖状态（文件数/字节数，spec 口径）。
	if opts.DryRun {
		files, bytes := treeStats(moduleDir)
		fmt.Fprintf(out, "🔍 预演: 将删除模块树 %s（%d 个文件, %d 字节）并重生成模块清单\n",
			filepath.ToSlash(moduleDir), files, bytes)
		if len(refs) > 0 {
			fmt.Fprintf(out, "⚠️ 模块被 %d 处外围 import, 实际执行将拒绝删除（先解除引用再退役）:\n", len(refs))
			for _, r := range refs {
				fmt.Fprintf(out, "  - %s\n", r)
			}
		} else {
			fmt.Fprintln(out, "✅ 依赖扫描: 无外围引用, 删除后项目编译不受影响")
		}
		return nil
	}

	if len(refs) > 0 {
		return fmt.Errorf("模块 %s 被 %d 处外围 import, 先解除引用再退役:\n  %s",
			opts.Name, len(refs), strings.Join(refs, "\n  "))
	}

	if err := os.RemoveAll(moduleDir); err != nil {
		return fmt.Errorf("删除模块树 %s 失败: %w", moduleDir, err)
	}
	fmt.Fprintf(out, "✅ 模块树已删除: %s\n", filepath.ToSlash(moduleDir))

	if err := RegenManifest(modulesDir); err != nil {
		return fmt.Errorf("模块 %s 树已删除, 但清单重生成失败: %w; 执行 mooth regen-manifest 修复清单", opts.Name, err)
	}

	// 配置段清理（[modules.<name>]——装时追加段的对称退役；幂等；
	// 失败仅警告——树已删，段残留可人工清，不反向报失败）
	if err := StripModuleConfigSection(opts.Name, filepath.Join("storage", "config", "config.toml")); err != nil {
		fmt.Fprintf(out, "⚠️  配置段清理失败: %v\n", err)
	}
	fmt.Fprintf(out, "✅ 模块清单已重生成: %s\n", filepath.Join(modulesDir, ManifestFile))
	fmt.Fprintf(out, "🎉 模块 %s 退役完成（ecode 号段随删除自动释放）\n", opts.Name)
	return nil
}

// treeStats 统计目录树内文件数与总字节数（预演展示用）。
func treeStats(dir string) (files, totalBytes int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		files++
		if info, err := d.Info(); err == nil {
			totalBytes += int(info.Size())
		}
		return nil
	})
	return files, totalBytes
}
