package newmod

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// registerFuncRe 模块根包的 Register 装配函数声明（暴露 Register 的模块才进清单）。
var registerFuncRe = regexp.MustCompile(`(?m)^func Register\(\)\s*\{`)

// manifestPath 清单文件落点（modules/modules.go，spec §9.9：mooth 独占维护）。
const manifestFile = "modules.go"

// RegenManifest 扫描 modulesDir 下暴露 Register() 的模块，整文件重写 modules/modules.go：
// import 按模块字母序 + RegisterAll 显式调用 + shared 平台级命令固定尾段
// （Row 3 裁决：尾段写死于模板，与模板仓清单形态一致）。输出经 gofmt。
func RegenManifest(modulesDir string) error {
	names, err := listRegisteredModules(modulesDir)
	if err != nil {
		return err
	}

	var sb strings.Builder
	sb.WriteString(`// Package modules 模块装配清单（spec §9.9）：本文件由 mooth 独占维护，
// 无人手工编辑；新增/删除模块 = mooth 重生成此清单。
package modules

import (
`)
	for _, name := range names {
		fmt.Fprintf(&sb, "\t\"server-api/modules/%s\"\n", name)
	}
	sb.WriteString("\tsharedlang \"server-api/shared/lang\"\n)\n\n")
	sb.WriteString(`// RegisterAll 登记全部模块（面/任务/命令/消费者/启动钩子）。
func RegisterAll() {
`)
	for _, name := range names {
		fmt.Fprintf(&sb, "\t%s.Register()\n", name)
	}
	if len(names) > 0 {
		sb.WriteString("\n")
	}
	sb.WriteString(`	// 平台级命令（shared 横切设施自带）
	sharedlang.RegisterCommands()
}
`)

	formatted, err := format.Source([]byte(sb.String()))
	if err != nil {
		return fmt.Errorf("清单格式化失败: %w\n--- 产出 ---\n%s", err, sb.String())
	}

	target := filepath.Join(modulesDir, manifestFile)
	if err := os.WriteFile(target, formatted, 0o644); err != nil {
		return fmt.Errorf("写清单 %s 失败: %w", target, err)
	}
	return nil
}

// listRegisteredModules 收集 modulesDir 下根包暴露 Register() 的模块名（字母序）。
// 空目录、无 Register 声明或只有 _test.go 声明的目录跳过。
func listRegisteredModules(modulesDir string) ([]string, error) {
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return nil, fmt.Errorf("读取模块目录 %s 失败: %w", modulesDir, err)
	}

	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue // modules.go 清单等非目录条目跳过
		}
		name := e.Name()
		ok, err := hasRegisterFunc(filepath.Join(modulesDir, name))
		if err != nil {
			return nil, err
		}
		if ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// hasRegisterFunc 模块根包直接子 .go 文件（不含 _test.go）中是否有 func Register() 声明。
func hasRegisterFunc(moduleDir string) (bool, error) {
	entries, err := os.ReadDir(moduleDir)
	if err != nil {
		return false, fmt.Errorf("读取模块 %s 失败: %w", moduleDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(moduleDir, e.Name()))
		if err != nil {
			return false, fmt.Errorf("读文件 %s 失败: %w", e.Name(), err)
		}
		if registerFuncRe.Match(data) {
			return true, nil
		}
	}
	return false, nil
}
