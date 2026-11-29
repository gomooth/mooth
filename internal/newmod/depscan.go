package newmod

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ScanModuleRefs AST 级依赖扫描：遍历 rootDir 下全部 .go 文件（含 _test.go——
// 测试文件同样是编译依赖）的 import 声明，返回引用了
// server-api/modules/<moduleName>（根包或任意子包）的文件相对路径
// （相对 rootDir，正斜杠分隔、字母序）；无命中返回 nil。
// modulesDir 为模块目录（自身树与清单排除的对象，支持 RemoveOptions.ModulesDir
// 覆盖语义——基名非 modules 亦正确）。排除被扫模块自身树
// （modulesDir/<moduleName>，树内引用随树消失）与 .git 目录。
// AST 级而非文本 grep：字符串字面量与注释中的模块路径不误报（模板仓
// guard_test/testhelper 实测存在该场景）。
// 坏 .go 文件报错点名文件，绝不静默跳过——漏检依赖会让删除后编译红。
func ScanModuleRefs(rootDir, modulesDir, moduleName string) ([]string, error) {
	want := "server-api/modules/" + moduleName
	selfTree := filepath.Join(modulesDir, moduleName)

	var refs []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || path == selfTree {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if path == filepath.Join(modulesDir, ManifestFile) {
			return nil // 清单 import 所有模块是预期状态（重生成对象），不算外围依赖
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			rel, _ := filepath.Rel(rootDir, path)
			return fmt.Errorf("解析 %s 失败: %w", filepath.ToSlash(rel), err)
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue // parser 保证 import 路径是合法字符串字面量，不可达
			}
			if p == want || strings.HasPrefix(p, want+"/") {
				rel, _ := filepath.Rel(rootDir, path)
				refs = append(refs, filepath.ToSlash(rel))
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(refs)
	return refs, nil
}
