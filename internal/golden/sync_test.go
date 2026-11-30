// Package golden 维护 mooth 仓 golden fixture 与 quick-server-template 模板仓的一致性
// （实施计划 Task M1）：fixture 是模板仓重构后模块结构的快照，供 new-module 渲染、
// 清单重生成、apigen/repogen 改版的对比测试做基准；模板仓结构漂移时此处先红。
package golden

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// fixtureRoot mooth 仓内 golden fixture 根（模拟模板仓 modules/ 目录布局）。
var fixtureRoot = filepath.Join("..", "..", "testdata", "golden", "modules")

// templateModulesDir 定位模板仓 modules/ 目录（mooth 的兄弟 checkout）。
// 独立 CI 只 checkout mooth 时跳过对比，fixture 存在性仍由 TestFixtureTreePresent 把关。
func templateModulesDir(t *testing.T) string {
	t.Helper()

	dir := filepath.Join("..", "..", "..", "quick-server-template", "modules")
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		t.Skipf("模板仓不可达（%s），跳过与模板仓的一致性对比", dir)
	}
	return dir
}

// TestFixtureTreePresent fixture 骨架必须齐备（不依赖模板仓路径）：
// 模块 example 整树、清单 modules.go、脱敏 account 样例。
// example 文件集镜像模板仓 A1 终态（consumer/test.go + core 词汇表/生产范本）。
func TestFixtureTreePresent(t *testing.T) {
	for _, p := range []string{
		filepath.Join(fixtureRoot, "modules.go"),
		filepath.Join(fixtureRoot, "example", "module.go"),
		filepath.Join(fixtureRoot, "example", "README.md"),
		filepath.Join(fixtureRoot, "example", "consumer", "test.go"),
		filepath.Join(fixtureRoot, "example", "internal", "core", "topics.go"),
		filepath.Join(fixtureRoot, "example", "internal", "core", "producer.go"),
		filepath.Join(fixtureRoot, "example", "langs", "zh-CN.json"),
		filepath.Join(fixtureRoot, "account", "facade.go"),
		filepath.Join(fixtureRoot, "account", "README.md"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("golden fixture 缺失 %s（应从模板仓复制，镜像其 example 终态）: %v", p, err)
		}
	}
}

// TestGoldenExampleMatchesTemplate example 树必须与模板仓逐字节一致（diff -r 语义）。
func TestGoldenExampleMatchesTemplate(t *testing.T) {
	want := filepath.Join(templateModulesDir(t), "example")
	got := filepath.Join(fixtureRoot, "example")

	diffs, err := diffTrees(want, got)
	if err != nil {
		t.Fatalf("diff example 树失败: %v", err)
	}
	for _, d := range diffs {
		t.Errorf("golden example 与模板仓不一致: %s", d)
	}
}

// TestGoldenManifestMatchesTemplate 清单 modules.go 必须与模板仓逐字节一致。
func TestGoldenManifestMatchesTemplate(t *testing.T) {
	want, err := os.ReadFile(filepath.Join(templateModulesDir(t), "modules.go"))
	if err != nil {
		t.Fatalf("读模板仓清单失败: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(fixtureRoot, "modules.go"))
	if err != nil {
		t.Fatalf("读 golden 清单失败: %v", err)
	}
	if !bytes.Equal(want, got) {
		t.Errorf("golden modules.go 与模板仓不一致:\n--- 模板仓 ---\n%s\n--- golden ---\n%s", want, got)
	}
}

// TestGoldenAccountSanitized account 为脱敏最小样例（不与模板仓 diff）：
// 必须保留 var Module V4 标记（供清单重生成扫描，发现正则 `var Module <别名>.IModule`）
// 与 11xxx 号段 README 声明（供号段扫描）。
func TestGoldenAccountSanitized(t *testing.T) {
	facade, err := os.ReadFile(filepath.Join(fixtureRoot, "account", "facade.go"))
	if err != nil {
		t.Fatalf("读脱敏 account 失败: %v", err)
	}
	if !bytes.Contains(facade, []byte("var Module fwmod.IModule")) {
		t.Error("脱敏 account 缺少 var Module V4 标记（清单重生成扫描依赖它）")
	}
	if !bytes.Contains(facade, []byte("func (m *module) Register()")) {
		t.Error("脱敏 account 缺少 module 生命周期 Register 方法（V4 装配入口）")
	}

	readme, err := os.ReadFile(filepath.Join(fixtureRoot, "account", "README.md"))
	if err != nil {
		t.Fatalf("读脱敏 account README 失败: %v", err)
	}
	if !bytes.Contains(readme, []byte("ecode: 11xxx")) {
		t.Error("脱敏 account README 缺少 ecode: 11xxx 号段声明（号段扫描依赖它）")
	}
}

// diffTrees 对比两棵目录树（文件集合 + 内容），返回差异描述列表。
func diffTrees(wantDir, gotDir string) ([]string, error) {
	wantFiles, err := listFiles(wantDir)
	if err != nil {
		return nil, err
	}
	gotFiles, err := listFiles(gotDir)
	if err != nil {
		return nil, err
	}

	var diffs []string
	wantSet := make(map[string]bool, len(wantFiles))
	for _, rel := range wantFiles {
		wantSet[rel] = true
		want, err := os.ReadFile(filepath.Join(wantDir, rel))
		if err != nil {
			return nil, err
		}
		got, err := os.ReadFile(filepath.Join(gotDir, rel))
		if err != nil {
			diffs = append(diffs, "golden 缺失文件 "+rel)
			continue
		}
		if !bytes.Equal(want, got) {
			diffs = append(diffs, "内容不一致 "+rel)
		}
	}
	for _, rel := range gotFiles {
		if !wantSet[rel] {
			diffs = append(diffs, "golden 多出文件 "+rel)
		}
	}
	return diffs, nil
}

// listFiles 递归列出目录内全部文件（相对路径，正斜杠分隔）。
func listFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files, err
}
