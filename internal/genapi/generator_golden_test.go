package genapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGenerateAPITargetsModuleLayout apigen 输出必须全部落在新模块结构内（Review Focus #5：
// 旧 internal/app/... 路径不得残留）——controller/request/response/service 落域子目录
// 与能力包子目录，route 落域包 router.go（域内聚布局，TEMPLATE_LAYOUT_V3）。
func TestGenerateAPITargetsModuleLayout(t *testing.T) {
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	// 预建目标模块树（I3 校验要求 modules/<m> 存在）
	if err := os.MkdirAll(filepath.Join(root, "modules", "order", "userapi"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFreshShell(t, root, "order", "userapi")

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

	// 落点断言（路径前缀 modules/<m>/...）
	mustExist := []string{
		filepath.Join("modules", "order", "userapi", "product", "controller.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "service.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "request.go"),
		filepath.Join("modules", "order", "internal", "service", "user", "product", "response.go"),
		filepath.Join("modules", "order", "userapi", "product", "router.go"),
	}
	for _, rel := range mustExist {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("apigen 应生成 %s: %v", rel, err)
		}
	}
	// 旧结构路径不得出现（Review Focus #5；含 V2 面包分组文件形态）
	for _, old := range []string{
		filepath.Join("internal", "app"),
		filepath.Join("repository"),
		filepath.Join("modules", "order", "userapi", "product.go"),
	} {
		if _, err := os.Stat(filepath.Join(root, old)); err == nil {
			t.Errorf("旧结构目录 %s 不应出现", old)
		}
	}

	// 内容锚点
	controller, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "product", "controller.go"))
	if err == nil {
		src := string(controller)
		if !strings.Contains(src, "package product") {
			t.Errorf("controller 包名应为 product（域）:\n%s", src)
		}
		if !strings.Contains(src, `"server-api/modules/order/internal/service/user/product"`) {
			t.Errorf("controller 应 import 能力包:\n%s", src)
		}
	} else {
		t.Errorf("读 controller 失败: %v", err)
	}

	service, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "service", "user", "product", "service.go"))
	if err == nil {
		src := string(service)
		if !strings.Contains(src, "package product") {
			t.Errorf("service 包名应为 product:\n%s", src)
		}
		if !strings.Contains(src, "type Service struct") {
			t.Errorf("能力包 Service 应导出（被面 import）:\n%s", src)
		}
		// trace 配套（log-trace 交付）：骨架应示范 *Context 日志形态，
		// 填肉者的参考锚点——避免无示范时随手写 slog.Info 丢链路
		if !strings.Contains(src, "slog.InfoContext") {
			t.Errorf("service 骨架应含 *Context 日志形态示范:\n%s", src)
		}
	} else {
		t.Errorf("读 service 失败: %v", err)
	}

	route, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "product", "router.go"))
	if err == nil {
		src := string(route)
		if !strings.Contains(src, "package product") {
			t.Errorf("route 分组文件包名应为 product（域包）:\n%s", src)
		}
		if !strings.Contains(src, "func Register(") {
			t.Errorf("route 应导出 Register 分组注册函数:\n%s", src)
		}
	} else {
		t.Errorf("读 route 失败: %v", err)
	}
}

// TestGenerateAPIRejectsInvalidDomain 非法域名（连字符等）必须拒绝（C4：
// domain 直接进包名/标识符，静默落盘 = 报成功但编译期才爆炸）。
func TestGenerateAPIRejectsInvalidDomain(t *testing.T) {
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	for _, domain := range []string{"my-product", "MyProduct", "2nd", "订单"} {
		info := APIInfo{Port: "user", Module: "order", Domain: domain, Endpoints: map[string]bool{"create": true}}
		err := GenerateAPI(info)
		if err == nil {
			t.Errorf("非法 domain %q 应拒绝", domain)
		}
	}
}

// TestGenerateAPIRequiresModule 目标模块树不存在必须拒绝（I3：typo 静默生成孤儿树）。
func TestGenerateAPIRequiresModule(t *testing.T) {
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	info := APIInfo{Port: "user", Module: "ghost", Domain: "product", Endpoints: map[string]bool{"create": true}}
	err = GenerateAPI(info)
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}
