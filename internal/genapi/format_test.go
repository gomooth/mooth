package genapi

import (
	"bytes"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/imports"
)

// TestGenerateAPIProductsFormatted 产物落盘即 gofmt 规范形态（A1）：
// format.Source(产物) 与产物字节相等；未格式化（模板缩进/空行漂移）即 FAIL。
func TestGenerateAPIProductsFormatted(t *testing.T) {
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	// 预建目标模块树 + 面壳（模块存在性与面壳存在性校验要求）
	writeFreshShell(t, root, "order", "userapi")
	seedEcodeAndLangs(t, root, "order")

	info := APIInfo{
		Port:        "user",
		Module:      "order",
		Domain:      "product",
		Description: "商品管理",
		Endpoints: map[string]bool{
			"paginate": true,
			"create":   true,
			"detail":   true,
			"modify":   true,
			"delete":   true,
		},
	}
	if err := GenerateAPI(info); err != nil {
		t.Fatalf("GenerateAPI 失败: %v", err)
	}

	products := []string{
		filepath.Join("modules", "order", "userapi", "product", "controller.go"),
		filepath.Join("modules", "order", "userapi", "product", "router.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "service.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "request.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "response.go"),
	}
	for _, rel := range products {
		src, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("产物缺失 %s: %v", rel, err)
		}
		formatted, err := format.Source(src)
		if err != nil {
			t.Fatalf("%s 语法破坏: %v", rel, err)
		}
		if !bytes.Equal(formatted, src) {
			t.Errorf("%s 未格式化（format.Source 输出应与产物字节相等）", rel)
		}
	}
}

// TestGenerateAPIServiceImportConditional service.go 的 log/slog import 随 paginate
// 端点条件化（A1b：slog 使用点只在 paginate 块内，-e write 无 paginate 时 import
// 未使用 = 编译失败——现存 bug 的回归锚）。
func TestGenerateAPIServiceImportConditional(t *testing.T) {
	writeOnly := APIInfo{
		Port:        "user",
		Module:      "order",
		Domain:      "product",
		Description: "商品管理",
		Endpoints:   map[string]bool{"create": true, "modify": true, "delete": true},
	}

	run := func(t *testing.T, info APIInfo) string {
		t.Helper()
		root := t.TempDir()
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(root); err != nil {
			t.Fatal(err)
		}
		defer os.Chdir(wd) //nolint:errcheck
		if err := os.MkdirAll(filepath.Join(root, "modules", "order", "userapi"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFreshShell(t, root, "order", "userapi")
		seedEcodeAndLangs(t, root, "order")
		if err := GenerateAPI(info); err != nil {
			t.Fatalf("GenerateAPI 失败: %v", err)
		}
		src, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "service", "user", "product", "service.go"))
		if err != nil {
			t.Fatalf("service.go 缺失: %v", err)
		}
		return string(src)
	}

	t.Run("write 预设无 paginate 不 import slog", func(t *testing.T) {
		src := run(t, writeOnly)
		if strings.Contains(src, `"log/slog"`) {
			t.Errorf("write 预设产物不应 import log/slog（未使用即编译失败）:\n%s", src)
		}
	})
	t.Run("all 预设含 paginate 保留 slog", func(t *testing.T) {
		src := run(t, APIInfo{
			Port:        "user",
			Module:      "order",
			Domain:      "product",
			Description: "商品管理",
			Endpoints: map[string]bool{
				"paginate": true, "create": true, "detail": true, "modify": true, "delete": true,
			},
		})
		if !strings.Contains(src, `"log/slog"`) || !strings.Contains(src, "slog.InfoContext") {
			t.Errorf("all 预设产物应 import 并使用 log/slog:\n%s", src)
		}
	})
}

// TestGenerateAPIPresetsImportUsage 三预设产物 import 全部被使用——经 imports.Process
// 幂等即同时覆盖「无未使用 import（编译可用）」与「goimports -l 双空（CI gate）」两条
// 口径（终审 Critical 2 回归锚：request.go 的 httpmodel/xerror 曾无条件 import，
// write/read 预设产物编译失败且 gate 红）。
func TestGenerateAPIPresetsImportUsage(t *testing.T) {
	presets := []struct {
		name      string
		endpoints map[string]bool
	}{
		{"all", map[string]bool{"paginate": true, "create": true, "detail": true, "modify": true, "delete": true}},
		{"read", map[string]bool{"paginate": true, "detail": true}},
		{"write", map[string]bool{"create": true, "modify": true, "delete": true}},
	}

	for _, preset := range presets {
		t.Run(preset.name+" 预设产物 import 无未使用", func(t *testing.T) {
			root := t.TempDir()
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(root); err != nil {
				t.Fatal(err)
			}
			defer os.Chdir(wd) //nolint:errcheck
			writeFreshShell(t, root, "order", "userapi")
			seedEcodeAndLangs(t, root, "order")
			if err := GenerateAPI(APIInfo{
				Port:        "user",
				Module:      "order",
				Domain:      "product",
				Description: "商品管理",
				Endpoints:   preset.endpoints,
			}); err != nil {
				t.Fatalf("GenerateAPI 失败: %v", err)
			}

			// 全部产物过 imports.Process 幂等断言（未使用 import 会被删除 → 不幂等即红）
			err = filepath.Walk(filepath.Join(root, "modules"), func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if info.IsDir() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				src, rerr := os.ReadFile(path)
				if rerr != nil {
					return rerr
				}
				processed, perr := imports.Process(path, src, nil)
				if perr != nil {
					t.Errorf("%s 语法/解析失败: %v", path, perr)
					return nil
				}
				if string(processed) != string(src) {
					t.Errorf("%s 含未使用 import 或未规范化形态（imports.Process 不幂等）:\n%s", filepath.Base(path), src)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
