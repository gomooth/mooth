// Package golden 维护 mooth 仓 golden fixture 与 quick-server-template 模板仓的一致性
// （实施计划 Task M1）：fixture 是模板仓重构后模块结构的快照，供 new-module 渲染、
// 清单重生成、apigen/repogen 改版的对比测试做基准；模板仓结构漂移时此处先红。
package golden

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureRoot mooth 仓内 golden fixture 根（模拟模板仓 modules/ 目录布局）。
var fixtureRoot = filepath.Join("..", "..", "testdata", "golden", "modules")

// templateModulesPath 模板仓 modules/ 目录（mooth 的兄弟 checkout），相对本包的
// 测试工作目录。包级变量而非函数内常量：用例可改指其他目录，验证找不到模板仓
// 时的跳过与失败分支。
var templateModulesPath = filepath.Join("..", "..", "..", "quick-server-template", "modules")

// requireTemplateRepoEnv 置为 1 时找不到模板仓按失败处理：独立 checkout 只有
// mooth 时跳过是正常形态，CI 需要确认模板仓在位时显式声明。
const requireTemplateRepoEnv = "MOOTH_REQUIRE_TEMPLATE_REPO"

// templateModulesDir 找到模板仓时原样返回路径；找不到时跳过并在输出里明示
// 「已跳过：未找到模板仓」，设置了 MOOTH_REQUIRE_TEMPLATE_REPO=1 则失败。独立 CI
// 只 checkout mooth 时跳过对比，fixture 存在性仍由 TestFixtureTreePresent 把关。
func templateModulesDir(t *testing.T) string {
	t.Helper()

	st, err := os.Stat(templateModulesPath)
	if err == nil && st.IsDir() {
		return templateModulesPath
	}
	missing := fmt.Sprintf("未找到模板仓（%s）", templateModulesPath)
	if os.Getenv(requireTemplateRepoEnv) == "1" {
		t.Fatalf("%s：已设置 %s=1，找不到模板仓按失败处理；请把模板仓 clone 到该路径", missing, requireTemplateRepoEnv)
	}
	t.Skipf("已跳过：%s；独立 checkout 下跳过属正常，需要比对时把模板仓 clone 到该路径", missing)
	return ""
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

// goldenProbeEnv 非空时 TestGoldenTemplateRepoMissing 充当子进程探针：把模板仓
// 路径指向该值后照常定位模板仓（结果是跳过、失败或正常返回）。
const goldenProbeEnv = "MOOTH_TEST_GOLDEN_TEMPLATE_PATH"

// TestGoldenTemplateRepoMissing 找不到模板仓时的两条分支：默认跳过并在输出里
// 明示「已跳过：未找到模板仓」；设置 MOOTH_REQUIRE_TEMPLATE_REPO=1 时失败。
// 跳过与失败都会终止当前用例，分支结果只能在子进程里观察——用例重新执行自身
// 所在的测试二进制，经环境变量把路径指向指定目录，再检查子进程的输出与退出码。
func TestGoldenTemplateRepoMissing(t *testing.T) {
	if dir, ok := os.LookupEnv(goldenProbeEnv); ok {
		templateModulesPath = dir
		if got := templateModulesDir(t); got != dir {
			t.Fatalf("找到模板仓时应原样返回路径 %q，实际 %q", dir, got)
		}
		return
	}

	missing := filepath.Join(t.TempDir(), "no-such-template-repo")
	present := t.TempDir()
	cases := []struct {
		name     string
		path     string // 探针指向的模板仓路径
		require  string // MOOTH_REQUIRE_TEMPLATE_REPO 的取值
		fails    bool   // 期望子进程以失败结束
		wants    []string
		notWants []string
	}{
		{
			name:  "找不到模板仓时跳过并明示",
			path:  missing,
			wants: []string{"--- SKIP", "已跳过：未找到模板仓"},
		},
		{
			name:     "声明必须找到时失败",
			path:     missing,
			require:  "1",
			fails:    true,
			wants:    []string{"--- FAIL", "未找到模板仓", requireTemplateRepoEnv + "=1"},
			notWants: []string{"--- SKIP"},
		},
		{
			name:     "找得到时不跳过",
			path:     present,
			notWants: []string{"--- SKIP", "--- FAIL"},
		},
		{
			name:     "声明必须找到且找得到时正常通过",
			path:     present,
			require:  "1",
			notWants: []string{"--- SKIP", "--- FAIL"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestGoldenTemplateRepoMissing$", "-test.v")
			cmd.Env = goldenProbeEnvList(tc.path, tc.require)
			out, err := cmd.CombinedOutput()
			if failed := err != nil; failed != tc.fails {
				t.Fatalf("子进程失败状态应为 %v，实际 err=%v；输出:\n%s", tc.fails, err, out)
			}
			for _, want := range tc.wants {
				if !strings.Contains(string(out), want) {
					t.Errorf("子进程输出应含 %q:\n%s", want, out)
				}
			}
			for _, notWant := range tc.notWants {
				if strings.Contains(string(out), notWant) {
					t.Errorf("子进程输出不应含 %q:\n%s", notWant, out)
				}
			}
		})
	}
}

// goldenProbeEnvList 探针子进程的环境：去掉宿主环境里的两个相关变量（避免宿主
// 的取值盖过用例指定的取值），再补上用例指定的取值。
func goldenProbeEnvList(path, require string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, goldenProbeEnv+"=") || strings.HasPrefix(kv, requireTemplateRepoEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, goldenProbeEnv+"="+path, requireTemplateRepoEnv+"="+require)
}
