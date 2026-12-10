package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/importfmt"
)

// moduleVarRe V4 模块根包的生命周期实例标记（var Module <别名>.IModule，别名无关）。
var moduleVarRe = regexp.MustCompile(`(?m)^var Module \w+\.IModule`)

// registerFuncRe V3 模块根包的 Register 装配函数声明（TEMPLATE_LAYOUT_V3 包级
// 函数形态；V3 检测用：声明在而 var Module 缺失即 V3）。
var registerFuncRe = regexp.MustCompile(`(?m)^func Register\(\)\s*\{`)

// registerMethodRe V4 生命周期方法形态的 Register 声明（module 接收者方法）。
// 与 registerFuncRe 共同构成 V3 检测的「有 Register 函数」侧：方法在而
// var Module 缺失（迁移半途被删标记行）同样按 V3 拒绝，绝不静默跳过。
var registerMethodRe = regexp.MustCompile(`(?m)^func \(\w+ \*?\w+\) Register\(\)\s*\{`)

// ManifestFile 清单文件落点（modules/modules.go， ：mooth 独占维护）。
// 导出供 cmd 层引用，消除 "modules.go" 字面量重复。
const ManifestFile = "modules.go"

// v3Error V3 形态硬报错（文案逐字锁定，清单扫描与 EnsureV4Module 共用）。
func v3Error(moduleName string) error {
	return fmt.Errorf("模块 %s 为 TEMPLATE_LAYOUT_V3 形态（有 Register 函数无 var Module），拒绝操作；迁移配方见 docs/new-module.md「V3→V4」节", moduleName)
}

// RegenManifest 扫描 modulesDir 下带 var Module 标记（V4 形态）的模块，整文件重写
// modules/modules.go：import 布局 = server-api 块（internal/global + 各模块字母序 +
// sharedlang）+ 空行 + fwmod 行；var all 切片按模块字母序 + Register/Release 循环 +
// shared 平台级命令固定尾段（尾段写死于模板——生成器不重排不删改，与模板仓清单形态一致）。
// 扫描到 V3 形态（有 Register 函数无 var Module）硬报错，绝不静默降级。
// 输出经 gofmt。
func RegenManifest(modulesDir string) error {
	names, err := listRegisteredModules(modulesDir)
	if err != nil {
		return err
	}

	var sb strings.Builder
	sb.WriteString(`// Package modules 模块装配清单：本文件由 mooth 独占维护，
// 无人手工编辑；新增/删除模块 = mooth 重生成此清单。
package modules

import (
	"server-api/internal/global"
`)
	for _, name := range names {
		fmt.Fprintf(&sb, "\t\"server-api/modules/%s\"\n", name)
	}
	sb.WriteString("\tsharedlang \"server-api/shared/lang\"\n\n\tfwmod \"github.com/gomooth/framework/module\"\n)\n\n")
	sb.WriteString("var all = []fwmod.IModule{\n")
	for _, name := range names {
		fmt.Fprintf(&sb, "\t%s.Module,\n", name)
	}
	sb.WriteString("}\n\n")
	sb.WriteString(`// RegisterAll 装配全部模块（Register 接线 + 模块级 Release 挂链：Release
// 时模块级先于设施级执行——模块收尾可能在 Release 里碰 DB/Redis）。
func RegisterAll() {
	for _, m := range all {
		m.Register()
		global.RegisterModuleRelease(m.Release)
	}

	// 平台级命令（shared 横切设施自带）
	sharedlang.RegisterCommands()
}
`)

	target := filepath.Join(modulesDir, ManifestFile)
	formatted, err := importfmt.Format(target, []byte(sb.String()))
	if err != nil {
		return fmt.Errorf("清单格式化失败: %w\n--- 产出 ---\n%s", err, sb.String())
	}

	if err := os.WriteFile(target, formatted, 0o644); err != nil {
		return fmt.Errorf("写清单 %s 失败: %w", target, err)
	}
	return nil
}

// EnsureV4Module 校验模块目录为 V4 形态（var Module \w+.IModule 存在，别名无关）；
// 检测到 V3 形态（有 func Register() 无 var Module，包级函数或 module 方法形态）
// 报错点名模块并给出迁移配方，绝不静默降级（静默清退即失效类红线）。
// 非模块目录（两者皆无，如空目录/纯资源目录）不算 V3，返回 nil。
func EnsureV4Module(moduleDir string) error {
	hasVar, hasRegister, err := scanModuleDir(moduleDir)
	if err != nil {
		return err
	}
	if !hasVar && hasRegister {
		return v3Error(filepath.Base(moduleDir))
	}
	return nil
}

// listRegisteredModules 收集 modulesDir 下根包带 var Module 标记的模块名（字母序）。
// 空目录、无标记或只有 _test.go 声明的目录跳过；同步收集 V3 目录（有 Register
// 声明而无 var Module 标记），非空则硬报错点名模块（多个以「、」连接）。
func listRegisteredModules(modulesDir string) ([]string, error) {
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return nil, fmt.Errorf("读取模块目录 %s 失败: %w", modulesDir, err)
	}

	var names, v3Dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue // modules.go 清单等非目录条目跳过
		}
		name := e.Name()
		hasVar, hasRegister, err := scanModuleDir(filepath.Join(modulesDir, name))
		if err != nil {
			return nil, err
		}
		switch {
		case hasVar:
			names = append(names, name)
		case hasRegister:
			v3Dirs = append(v3Dirs, name)
		}
	}
	if len(v3Dirs) > 0 {
		return nil, v3Error(strings.Join(v3Dirs, "、"))
	}
	sort.Strings(names)
	return names, nil
}

// scanModuleDir 扫描模块根包直接子 .go 文件（不含 _test.go）：返回 var Module
// 标记（V4 发现标记，别名无关）与 Register 装配声明（V3 包级函数或 module 方法
// 形态均算）是否命中。
func scanModuleDir(moduleDir string) (hasVar, hasRegister bool, err error) {
	entries, err := os.ReadDir(moduleDir)
	if err != nil {
		return false, false, fmt.Errorf("读取模块 %s 失败: %w", moduleDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(moduleDir, e.Name()))
		if err != nil {
			return false, false, fmt.Errorf("读文件 %s 失败: %w", e.Name(), err)
		}
		if moduleVarRe.Match(data) {
			hasVar = true
		}
		if registerFuncRe.Match(data) || registerMethodRe.Match(data) {
			hasRegister = true
		}
	}
	return hasVar, hasRegister, nil
}
