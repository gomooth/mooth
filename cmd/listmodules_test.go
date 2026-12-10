package cmd

import (
	"bytes"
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
	_ = rOut.Close()
	_ = rErr.Close()
	return string(out), string(errOut)
}

// TestListModulesShowsFactoryTrackingForEmptyVersion 版本字段口径守护：
// 索引条目 version 空串的成品件，人读输出渲染「（随仓）」——市场仓 tag
// 供 --version 取版（README 版本语义），模块级无独立版本号，空串直出
// 会留空版本列（读不出取版口径）；出厂件空串仍渲染「（随模板）」
// （随模板仓演进，非市场安装形态）；非空版本原样显示。
func TestListModulesShowsFactoryTrackingForEmptyVersion(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".mooth-index.toml", `[[module]]
name = "account"
description = "出厂件（空版本）"
version = ""
ecode_segment = "11000-11999"
factory = true

[[module]]
name = "notify"
description = "成品件（非空版本）"
version = "v1.0.0"
ecode_segment = "102000-102999"
factory = false

[[module]]
name = "rbac"
description = "成品件（版本字段退役）"
version = ""
ecode_segment = "101000-101999"
factory = false
`)
	write("modules/account/.mooth-module", "name = \"account\"\n")
	write("modules/notify/.mooth-module", "name = \"notify\"\n")
	write("modules/rbac/.mooth-module", "name = \"rbac\"\n")

	var out, errOut bytes.Buffer
	if code := runListModules(&out, &errOut, root, "", "", false); code != 0 {
		t.Fatalf("正常源应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	rendered := out.String()

	findLine := func(name string) string {
		for _, ln := range strings.Split(rendered, "\n") {
			if strings.HasPrefix(ln, name) {
				return ln
			}
		}
		return ""
	}
	for _, want := range []struct{ name, label string }{
		{"rbac", "（随仓）"},
		{"account", "（随模板）"},
		{"notify", "v1.0.0"},
	} {
		line := findLine(want.name)
		if line == "" {
			t.Fatalf("%s 行缺失:\n%s", want.name, rendered)
		}
		if !strings.Contains(line, want.label) {
			t.Errorf("%s 行版本列应显示 %s（现为 %q）:\n%s", want.name, want.label, line, rendered)
		}
	}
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
