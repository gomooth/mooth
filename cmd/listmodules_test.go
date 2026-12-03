package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildMiniMarketSource 手搭迷你市场源（单条目索引+同构树——cmd 层
// 输出契约测试夹具）。
func buildMiniMarketSource(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".mooth-index.toml", `[[module]]
name = "notify"
description = "测试条目"
version = "v1.0.0"
ecode_segment = "102000-102999"
factory = false
`)
	write("modules/notify/.mooth-module", "name = \"notify\"\n")
	return root
}

// captureOut 管道捕获 stdout/stderr（f 执行期间）。
func captureOut(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		_ = wOut.Close()
		_ = wErr.Close()
	}()
	f()
	_ = wOut.Close()
	_ = wErr.Close()
	out, _ := io.ReadAll(rOut)
	errOut, _ := io.ReadAll(rErr)
	return string(out), string(errOut)
}

func TestRunListModulesJSONOutputContract(t *testing.T) {
	root := buildMiniMarketSource(t)

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, root, "", "", true); code != 0 {
			t.Errorf("正常源应退出码 0: %d", code)
		}
	})
	if !strings.Contains(stdout, "\"modules\"") || !strings.Contains(stdout, "\"notify\"") {
		t.Errorf("stdout 应含 JSON 模块数组: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("成功路径 stderr 应空: %q", stderr)
	}
}

func TestRunListModulesErrorGoesToStderr(t *testing.T) {
	badSource := t.TempDir() // 无索引目录——LoadIndex 报错

	for _, jsonMode := range []bool{false, true} {
		stdout, stderr := captureOut(t, func() {
			if code := runListModules(os.Stdout, os.Stderr, badSource, "", "", jsonMode); code != 1 {
				t.Errorf("坏源应退出码 1: %d", code)
			}
		})
		if !strings.Contains(stderr, "❌") {
			t.Errorf("错误应走 stderr（jsonMode=%v）: %q", jsonMode, stderr)
		}
		if jsonMode && stdout != "" {
			// --json 模式 stdout 是机器契约——错误路径不污染
			t.Errorf("--json 错误路径 stdout 应空: %q", stdout)
		}
	}
}
