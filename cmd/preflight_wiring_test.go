package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/preflight"
)

// TestRunPreflightRejectsWithoutTouchingRepo 升级方向硬报错时当前目录零改动
// （E 波甲的接线契约：前置对拍先于一切写盘——版本不匹配时模板仓一个字节
// 都不能动。Review Focus #3 的 cmd 层锚）。
func TestRunPreflightRejectsWithoutTouchingRepo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mooth-layout"), []byte("TEMPLATE_LAYOUT_V6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module server-api\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 模板仓敏感面样本：engines.go 与一个模块文件
	if err := os.MkdirAll(filepath.Join(dir, "modules", "order"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"internal/server/queuer/engines.go", "modules/order/module.go"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("package p\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	before := snapshotDir(t, dir)
	t.Chdir(dir)

	warning, err := runPreflight()
	if err == nil || !strings.Contains(err.Error(), preflight.InstallHint) {
		t.Fatalf("模板 V6 > mooth V5 应硬报错含重装指令，实际 warning=%q err=%v", warning, err)
	}
	after := snapshotDir(t, dir)
	if before != after {
		t.Error("对拍硬报错后目录树被改动（前置必须先于一切写盘）")
	}
}

// snapshotDir 目录树快照（相对路径 + 内容 hash，序稳定）。
func snapshotDir(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		sum := sha256.Sum256(data)
		lines = append(lines, fmt.Sprintf("%s %s", rel, hex.EncodeToString(sum[:])))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestRunPreflightPassEqual 相等标记放行（warning/err 双空）。
func TestRunPreflightPassEqual(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mooth-layout"), []byte("TEMPLATE_LAYOUT_V5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	warning, err := runPreflight()
	if err != nil || warning != "" {
		t.Errorf("相等应静默放行，实际 warning=%q err=%v", warning, err)
	}
}

// TestFinishBuildGreen finishBuild 在可编译目录返回 nil（真跑 go build）。
func TestFinishBuildGreen(t *testing.T) {
	t.Chdir(filepath.Join("..", "internal", "preflight", "testdata", "mini"))
	if err := finishBuild(); err != nil {
		t.Errorf("mini fixture 应编译绿，实际: %v", err)
	}
}

// TestShouldFinishBuild remove-module --dry-run 不写盘、无验证对象——
// 收尾编译跳过（Review Focus #7）。
func TestShouldFinishBuild(t *testing.T) {
	if shouldFinishBuild(true) {
		t.Error("dry-run 不应跑收尾编译（未写盘）")
	}
	if !shouldFinishBuild(false) {
		t.Error("实际删除应跑收尾编译（验证删得干净）")
	}
}

// TestReportPreflightWarningStderr 放行警告必须落 stderr（spec 甲节：警告
// 不混入 stdout——脚本管道时 stdout 是数据流；终审 Minor #2）。
func TestReportPreflightWarningStderr(t *testing.T) {
	saved := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	reportPreflightWarning("测试警告内容")
	os.Stderr = saved
	w.Close()
	var buf strings.Builder
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "测试警告内容") {
		t.Errorf("警告应落 stderr，实际 stderr 内容: %q", buf.String())
	}
}
