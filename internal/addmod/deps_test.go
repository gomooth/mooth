package addmod

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCheckThirdParty 三方依赖检测：家族包/本项目/std 免检；真三方对照
// go.mod（缺=missing）。
func TestCheckThirdParty(t *testing.T) {
	dir := t.TempDir()
	mod := filepath.Join(dir, "rbac")
	os.MkdirAll(mod, 0o755)
	os.WriteFile(filepath.Join(mod, "a.go"), []byte(`package rbac

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/gomooth/xerror"
	"server-api/internal/global"
)

var _ = context.Background
var _ = gin.New
var _ = xerror.New
var _ = global.Config
`), 0o644)

	gomod := filepath.Join(dir, "go.mod")
	os.WriteFile(gomod, []byte(`module server-api

require (
	github.com/gin-gonic/gin v1.9.0
)
`), 0o644)

	// gin 已声明 → 零缺失
	missing, err := CheckThirdParty(mod, gomod)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Errorf("已声明依赖应零缺失: %v", missing)
	}

	// 引入未声明三方 → missing
	os.WriteFile(filepath.Join(mod, "b.go"), []byte("package rbac\n\nimport \"github.com/some/other\"\n\nvar _ = other.X\n"), 0o644)
	missing, err = CheckThirdParty(mod, gomod)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "github.com/some/other" {
		t.Errorf("未声明依赖应报缺失: %v", missing)
	}
}
