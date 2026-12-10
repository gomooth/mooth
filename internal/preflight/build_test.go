package preflight

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestBuildVerify 收尾编译自检：go build ./... 的真实跑（fixture
// 极小仓，秒级）——「E2E 冒烟必须含产物编译类验证，否则检查在损坏
// 产物上假绿」。绿 fixture 返回 nil；红 fixture 报错须三段式：头行（产物已
// 生成但未过编译）、go build 输出透传、指路行（doctor 定位 + 产物保留不回滚）。
func TestBuildVerify(t *testing.T) {
	if err := BuildVerify(filepath.Join("testdata", "mini")); err != nil {
		t.Errorf("mini fixture 应编译绿，实际: %v", err)
	}

	err := BuildVerify(filepath.Join("testdata", "broken"))
	if err == nil {
		t.Fatal("broken fixture 应编译红，实际 nil")
	}
	msg := err.Error()
	for _, want := range []string{"产物已生成但未过编译", "go build", "mooth doctor", "go vet ./..."} {
		if !strings.Contains(msg, want) {
			t.Errorf("报错应含 %q，实际: %s", want, msg)
		}
	}
	// go build 真输出必须透传（不能只报「失败」不给原因）
	if !strings.Contains(msg, "undefinedSymbol") {
		t.Errorf("报错应透传 go build 输出（含 undefinedSymbol），实际: %s", msg)
	}

	// repoRoot 不存在：报错不 panic
	if err := BuildVerify(filepath.Join("testdata", "no-such-dir")); err == nil {
		t.Error("不存在目录应报错")
	}
}

// TestBuildVerifyHermetic BuildVerify 不得在受检目录留下编译产物（go build ./... 在单 main 包目录会把可执行文件写到 cwd——
// fixture 被测试反复改写、git 树永久脏）。构建后本次新产生的可执行文件即被清掉。
func TestBuildVerifyHermetic(t *testing.T) {
	dir := filepath.Join("testdata", "mini")
	bin := filepath.Join(dir, "mini")
	os.Remove(bin) // 若上次非 hermetic 运行残留（ignore not-exist）

	if err := BuildVerify(dir); err != nil {
		t.Fatalf("mini 应编译绿: %v", err)
	}
	if _, err := os.Stat(bin); err == nil {
		t.Error("BuildVerify 在受检目录留下了编译产物（本次构建新产生的可执行文件应被清掉）")
	}
	// 目录文件集恒定：恰为 fixture 源文件（无新增产物）
	entries, _ := os.ReadDir(dir)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	want := []string{"go.mod", "main.go"}
	if len(names) != len(want) || names[0] != want[0] || names[1] != want[1] {
		t.Errorf("fixture 目录应恰含 %v，实际 %v", want, names)
	}
}

// TestBuildVerifyNotAModule cwd 非 Go module 的报错指路（改自 1：
// 「常见原因」原只列漂移/手工冲突，真实成因是 cwd 非 go module/非模板仓根）。
func TestBuildVerifyNotAModule(t *testing.T) {
	dir := t.TempDir() // 无 go.mod
	err := BuildVerify(dir)
	if err == nil {
		t.Fatal("非 module 目录应报错")
	}
	if !strings.Contains(err.Error(), "非 Go module") || !strings.Contains(err.Error(), "模板仓根") {
		t.Errorf("报错应指路「非 Go module/模板仓根」成因，实际: %s", err.Error())
	}
}

// writeModule 在 dir 建最小模块夹具：go.mod（module 行取 modPath）加
// files（相对路径 → 源码）。
func writeModule(t *testing.T, dir, modPath string, files map[string]string) {
	t.Helper()
	all := map[string]string{"go.mod": "module " + modPath + "\n\ngo 1.27\n"}
	for rel, src := range files {
		all[rel] = src
	}
	for rel, src := range all {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBuildVerifyRejectsOffChainPackageError 非主链包含编译错误：main 不依赖
// 的包有语法错误，自检须报错并透传输出。只编译主程序依赖闭包的构建形态下
// 这类包从不参与，项目坏掉仍报成功。
func TestBuildVerifyRejectsOffChainPackageError(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "offchain", map[string]string{
		"main.go":       "package main\n\nfunc main() {}\n",
		"orphan/bad.go": "package orphan\n\nfunc Broken() {\n", // 未闭合：语法错误
	})

	err := BuildVerify(dir)
	if err == nil {
		t.Fatal("非主链包含语法错误应报错，实际 nil")
	}
	msg := err.Error()
	for _, want := range []string{"go build ./...", "bad.go"} {
		if !strings.Contains(msg, want) {
			t.Errorf("报错应含 %q，实际: %s", want, msg)
		}
	}
}

// TestBuildVerifyRejectsBrokenTestFile 测试文件引用不存在的符号：编译不看
// 测试文件，只有静态检查会把测试文件一并编译——自检须报错并点明是这一步。
func TestBuildVerifyRejectsBrokenTestFile(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "brokentest", map[string]string{
		"main.go":      "package main\n\nfunc main() {}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestProbe(t *testing.T) {\n\tundefinedInTest()\n}\n",
	})

	err := BuildVerify(dir)
	if err == nil {
		t.Fatal("测试文件引用不存在的符号应报错，实际 nil")
	}
	msg := err.Error()
	for _, want := range []string{"go vet ./...", "undefinedInTest"} {
		if !strings.Contains(msg, want) {
			t.Errorf("报错应含 %q，实际: %s", want, msg)
		}
	}
}

// TestBuildVerifyLeavesNoArtifactOnSingleMain 夹具只有一个 main 包：自检通过，
// 且受检目录不新增任何文件——不带 -o 的 go build ./... 在「恰好只匹配一个
// main 包」时会把可执行文件写到当前目录，自检须自行清掉。可执行文件名取
// 模块路径最后一个非主版本段（与 go 的缺省输出名一致），两种形态都覆盖。
func TestBuildVerifyLeavesNoArtifactOnSingleMain(t *testing.T) {
	cases := map[string]string{
		"plain":         "singlemain",
		"major-version": "example.com/singlemain/v2",
	}
	for name, modPath := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeModule(t, dir, modPath, map[string]string{
				"main.go": "package main\n\nfunc main() {}\n",
			})

			if err := BuildVerify(dir); err != nil {
				t.Fatalf("单 main 包夹具应自检通过，实际: %v", err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			sort.Strings(names)
			if want := []string{"go.mod", "main.go"}; !reflect.DeepEqual(names, want) {
				t.Errorf("受检目录应恰含 %v，实际 %v", want, names)
			}
		})
	}
}

// TestBuildVerifyKeepsPreexistingArtifactPath 受检目录在构建前就有与可执行文件
// 同名的文件：go build 拒绝覆盖它而报错，自检不得把它当作本次产物删掉。
func TestBuildVerifyKeepsPreexistingArtifactPath(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "singlemain", map[string]string{
		"main.go":    "package main\n\nfunc main() {}\n",
		"singlemain": "keep\n",
	})

	if err := BuildVerify(dir); err == nil {
		t.Fatal("同名文件挡住构建输出时应报错，实际 nil")
	}
	keep := filepath.Join(dir, "singlemain")
	data, err := os.ReadFile(keep)
	if err != nil || string(data) != "keep\n" {
		t.Fatalf("构建前已有的同名文件应原样保留，实际 %q err=%v", data, err)
	}
}
