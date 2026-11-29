package preflight

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestBuildVerify 收尾编译自检（E 波乙）：go build ./... 的真实跑（fixture
// 极小仓，秒级）——A 波教训「E2E 冒烟必须含产物编译类验证，否则检查在损坏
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
	for _, want := range []string{"产物已生成但未过编译", "go build", "mooth doctor"} {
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

// TestBuildVerifyHermetic BuildVerify 不得在受检目录留下编译产物（终审
// Critical #1：go build ./... 在单 main 包目录会把可执行文件写到 cwd——
// fixture 被测试反复改写、git 树永久脏。hermetic 形态：-o 临时目录，产物
// 不落受检仓）。
func TestBuildVerifyHermetic(t *testing.T) {
	dir := filepath.Join("testdata", "mini")
	bin := filepath.Join(dir, "mini")
	os.Remove(bin) // 若上次非 hermetic 运行残留（ignore not-exist）

	if err := BuildVerify(dir); err != nil {
		t.Fatalf("mini 应编译绿: %v", err)
	}
	if _, err := os.Stat(bin); err == nil {
		t.Error("BuildVerify 在受检目录留下了编译产物（应 hermetic -o 临时目录）")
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

// TestBuildVerifyNotAModule cwd 非 Go module 的报错指路（终审 Minor #1：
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
