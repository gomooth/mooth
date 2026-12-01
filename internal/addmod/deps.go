package addmod

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CheckThirdParty 三方依赖检测：扫模块子树 .go 的 import 段，取非
// server-api 前缀、非 gomooth 家族、非 std 的包路径，对照目标仓
// go.mod 的 require 块——缺失即返回（安装器报错指路 go get，不自动
// 拉取——网络形态保守）。
func CheckThirdParty(moduleRoot, targetGoMod string) (missing []string, err error) {
	var imports []string
	fset := token.NewFileSet()
	_ = filepath.Walk(moduleRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if perr != nil {
			return nil // 语法异常文件跳过（保守：不因单文件废检测）
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			imports = append(imports, p)
		}
		return nil
	})

	third := make(map[string]struct{})
	for _, p := range imports {
		if isLocalOrFamilyOrStd(p) {
			continue
		}
		third[p] = struct{}{}
	}

	gomod, err := os.ReadFile(targetGoMod)
	if err != nil {
		return nil, fmt.Errorf("读目标 go.mod 失败: %w", err)
	}
	for p := range third {
		if !goModHasRequire(string(gomod), p) {
			missing = append(missing, p)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// isLocalOrFamilyOrStd 本项目/家族/标准库判定（std=路径首段无 dot）。
func isLocalOrFamilyOrStd(p string) bool {
	if p == "server-api" || strings.HasPrefix(p, "server-api/") {
		return true
	}
	if strings.HasPrefix(p, "github.com/gomooth/") {
		return true
	}
	first := strings.SplitN(p, "/", 2)[0]
	return !strings.Contains(first, ".")
}

// goModHasRequire go.mod require 块含包路径（前缀匹配——子包归父模块）。
func goModHasRequire(gomod, pkg string) bool {
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "github.com/") && !strings.Contains(line, " ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "//"))
		for _, f := range fields {
			f = strings.Trim(f, `"`)
			if strings.HasPrefix(pkg, f) && f != "" {
				return true
			}
		}
	}
	return false
}
