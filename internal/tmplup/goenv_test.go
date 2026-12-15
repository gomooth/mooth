package tmplup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// TestReadModuleName 解析 go.mod module 行（注释干扰不误读）。
func TestReadModuleName(t *testing.T) {
	root := t.TempDir()
	content := `// server-api 项目
module server-api

go 1.27

require github.com/gomooth/framework v0.5.0
`
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := ReadModuleName(root)
	if err != nil {
		t.Fatal(err)
	}
	if name != "server-api" {
		t.Fatalf("模块名 = %q, want server-api", name)
	}
}

// TestReadModuleNameMissing 无 go.mod：error（目标形态非模板仓）。
func TestReadModuleNameMissing(t *testing.T) {
	_, err := ReadModuleName(t.TempDir())
	if err == nil {
		t.Fatal("无 go.mod 应报错")
	}
}

// TestReadModuleNameCustom 改名仓：读出非 server-api 的名（入口闸据此硬报错）。
func TestReadModuleNameCustom(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module my-app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := ReadModuleName(root)
	if err != nil {
		t.Fatal(err)
	}
	if name != "my-app" {
		t.Fatalf("模块名 = %q, want my-app", name)
	}
}

// TestOriginFileNaming 单值标记无格式后缀（家族命名规则钉测）：新落点在
// .mooth/ 下仍无格式后缀；旧落点名保持不变（双读兜底的契约面）。
func TestOriginFileNaming(t *testing.T) {
	if OriginFile != moothpaths.OriginFile {
		t.Fatalf("OriginFile = %q, want %s（.mooth/ 下单值标记）", OriginFile, moothpaths.OriginFile)
	}
	if LegacyOriginFile != moothpaths.LegacyOriginFile {
		t.Fatalf("LegacyOriginFile = %q, want %s（旧落点名不变）", LegacyOriginFile, moothpaths.LegacyOriginFile)
	}
}
