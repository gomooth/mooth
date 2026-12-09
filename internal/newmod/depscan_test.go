package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeGoFile 测试辅助：落一个 .go 文件（自动建父目录）。
func writeGoFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// impSrc 构造只含单个 import 声明的合法 Go 源（depscan 只关心 import 块）。
func impSrc(pkg, importPath string) string {
	return fmt.Sprintf("package %s\n\nimport (\n\t%q\n)\n", pkg, importPath)
}

// TestScanModuleRefsHit 外围文件 import 模块根包 → 命中并按字母序返回相对路径。
func TestScanModuleRefsHit(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))
	writeGoFile(t, filepath.Join(root, "internal", "app.go"), impSrc("app", "server-api/modules/example"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	want := []string{"cmd/main.go", "internal/app.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("命中列表 = %v, want %v", got, want)
	}
}

// TestScanModuleRefsSubpackage import 模块子包（如 internal/core）同样算依赖。
func TestScanModuleRefsSubpackage(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example/internal/core"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if !slices.Equal(got, []string{"cmd/main.go"}) {
		t.Fatalf("命中列表 = %v, want [cmd/main.go]", got)
	}
}

// TestScanModuleRefsPrefixNotConfused examplemod 不是 example 的引用——
// 前缀相同但非同包（无 / 边界）不得命中（Review Focus #3）。
func TestScanModuleRefsPrefixNotConfused(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/examplemod"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("不应命中前缀混淆包, got %v", got)
	}
}

// TestScanModuleRefsIgnoresStringsAndComments 字符串字面量与注释里的模块
// 路径不是 import 声明, 不得误报（Review Focus #4, 模板仓 guard_test 实测场景）。
func TestScanModuleRefsIgnoresStringsAndComments(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	src := `package main

// "server-api/modules/example" 注释提及
var s = "server-api/modules/example"
var _ = s + "server-api/modules/example/internal/core"
`
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), src)

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("字符串/注释不得误报为依赖, got %v", got)
	}
}

// TestScanModuleRefsExcludesSelfTree 被扫模块自身树内的 import（含自引用
// 子包）不算外围依赖——树都要删了, 树内引用随树消失。
func TestScanModuleRefsExcludesSelfTree(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "modules", "example", "consumer", "run.go"),
		impSrc("consumer", "server-api/modules/example/internal/core"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("模块自身树不得命中, got %v", got)
	}
}

// TestScanModuleRefsIgnoresManifest 清单 modules/modules.go import 所有模块
// 是预期状态（mooth 独占维护, 退役时会被重生成）, 不算外围依赖。
func TestScanModuleRefsIgnoresManifest(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "modules", "modules.go"), impSrc("modules", "server-api/modules/example"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("清单 import 不得算外围依赖, got %v", got)
	}
}

// TestScanModuleRefsSkipsDotDirs 点开头的目录不参与扫描（与 go 工具对 ./...
// 的约定一致）：gen-api 覆盖前的备份目录 .mooth-gen-backup 在项目根下镜像了
// 模块的相对路径, 其中的引用不是编译依赖；点开头目录里的坏文件也不该让
// 扫描报错。普通目录里的引用照常被扫到。
func TestScanModuleRefsSkipsDotDirs(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	// 备份目录里的 controller.go 原件（镜像 modules/<m>/... 相对路径）
	writeGoFile(t, filepath.Join(root, ".mooth-gen-backup", "20261209-160008", "modules", "example",
		"userapi", "product", "controller.go"),
		impSrc("product", "server-api/modules/example/internal/service/user/product"))
	writeGoFile(t, filepath.Join(root, ".scratch", "ref.go"), impSrc("scratch", "server-api/modules/example"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))

	t.Run("点开头目录里的引用不计入", func(t *testing.T) {
		got, err := scanRefs(t, root, "example")
		if err != nil {
			t.Fatalf("ScanModuleRefs 报错: %v", err)
		}
		if want := []string{"cmd/main.go"}; !slices.Equal(got, want) {
			t.Fatalf("点开头目录里的引用不得计入, 普通目录里的引用照常命中, got %v, want %v", got, want)
		}
	})

	t.Run("点开头目录里的坏文件不报错", func(t *testing.T) {
		writeGoFile(t, filepath.Join(root, ".cache", "bad.go"), "not go code\n")
		if _, err := scanRefs(t, root, "example"); err != nil {
			t.Fatalf("点开头目录里的坏文件不得让扫描报错, 实际: %v", err)
		}
	})
}

// TestScanModuleRefsRootDotDirStillScanned 跳过规则只作用于项目根之下的目录：
// 项目根自身以点开头时（如 ~/.project）整棵树照常扫描, 不得连根跳过。
func TestScanModuleRefsRootDotDirStillScanned(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".project")
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))

	got, err := scanRefs(t, root, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if want := []string{"cmd/main.go"}; !slices.Equal(got, want) {
		t.Fatalf("项目根以点开头时普通目录里的引用应照常命中, got %v, want %v", got, want)
	}
}

// TestScanModuleRefsParseError 坏 .go 文件（缺 package 声明）→ 报错点名
// 文件, 绝不静默跳过（漏检依赖比报错危险）。
func TestScanModuleRefsParseError(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, filepath.Join(root, "modules", "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(root, "cmd", "bad.go"), "not go code\n")

	_, err := scanRefs(t, root, "example")
	if err == nil {
		t.Fatal("坏文件应报错, got nil")
	}
	if !strings.Contains(err.Error(), "cmd/bad.go") {
		t.Fatalf("报错应点名文件 cmd/bad.go, got %v", err)
	}
}

// scanRefs 薄封装：本组测试模块目录固定为 root/modules。
func scanRefs(t *testing.T, root, name string) ([]string, error) {
	t.Helper()
	return ScanModuleRefs(root, filepath.Join(root, "modules"), name)
}

// TestScanModuleRefsCustomModulesDir 模块目录基名非 modules（库层
// RemoveOptions.ModulesDir 覆盖语义）时, 自身树与清单排除仍生效——
// 硬编码 modules 基名会让覆盖场景的自树 import 全数误报为外围依赖。
func TestScanModuleRefsCustomModulesDir(t *testing.T) {
	root := t.TempDir()
	mods := filepath.Join(root, "mods")
	writeGoFile(t, filepath.Join(mods, "example", "module.go"), v4StubSrc("example"))
	writeGoFile(t, filepath.Join(mods, "modules.go"), impSrc("modules", "server-api/modules/example"))
	writeGoFile(t, filepath.Join(mods, "example", "consumer", "run.go"),
		impSrc("consumer", "server-api/modules/example/internal/core"))
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))

	got, err := ScanModuleRefs(root, mods, "example")
	if err != nil {
		t.Fatalf("ScanModuleRefs 报错: %v", err)
	}
	if !slices.Equal(got, []string{"cmd/main.go"}) {
		t.Fatalf("自定义模块目录下应只命中外围引用, got %v", got)
	}
}
