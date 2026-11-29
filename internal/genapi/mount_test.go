package genapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/imports"
)

// freshShell 照 newmod face_http.go.tmpl 渲染产物形态（TEMPLATE_LAYOUT_V5：
// import account 块、受保护组 protected、NOTE 锚、注释示例行
// // product.Register(protected)）——gen-api 挂载的主旅程起点。
const freshShell = `// Package userapi order 模块用户端面（薄：controller 与路由挂载，spec §8）。
// 只准 import internal/service/user（+ core 只读）；请求/响应 DTO 与格式校验在本包。
package userapi

import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"
)

// Register 挂载 order 模块用户端路由（由端口运行器调用）。
func Register(router *gin.Engine) {
	// 模块存活探针（公开）
	router.GET("/order/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"module": "order", "face": "userapi"})
	})

	// 受保护组（面壳建现成组，业务域收组不自建；认证域例外：公开+受保护两组域内自建）
	protected := router.Group("/order", account.Facade.UserGuard()...)
	// 空组占位引用（首个 gen-api 挂载前 protected 未被使用会编译红；挂载后此行冗余但合法，可删）
	_ = protected

	// NOTE: 域 Register 在此组合（受保护域收 protected；公开域收 router）
	// product.Register(protected)
}
`

// v4Shell 旧形态面壳（TEMPLATE_LAYOUT_V4：无 protected 组）——门禁用例 fixture。
const v4Shell = `// Package userapi order 模块用户端面（薄：controller 与路由挂载，spec §8）。
// 只准 import internal/service/user（+ core 只读）；请求/响应 DTO 与格式校验在本包。
package userapi

import "github.com/gin-gonic/gin"

// Register 挂载 order 模块用户端路由（由端口运行器调用）。
func Register(router *gin.Engine) {
	// 模块存活探针（后续路由分组在此注册；JWT/角色中间件由端口策略组合）
	router.GET("/order/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"module": "order", "face": "userapi"})
	})

	// NOTE: 域 Register 在此组合（import + 调用；受保护组的中间件组合留面壳，
	// 业务域收现成组不自建；认证域例外：公开+受保护两组域内自建）
	// user.Register(router)
}
`

// setupMountProject 预建 modules/order + 可选面壳 main.go，Chdir 进临时项目根。
func setupMountProject(t *testing.T, shellContent string) string {
	t.Helper()
	return setupMountProjectAt(t, shellContent, "userapi")
}

// setupMountProjectAt setupMountProject 的面参数化版（adminapi/openapi 面用例）。
func setupMountProjectAt(t *testing.T, shellContent, faceDir string) string {
	t.Helper()
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.MkdirAll(filepath.Join(root, "modules", "order", faceDir), 0o755); err != nil {
		t.Fatal(err)
	}
	// D 波：GenerateAPI 的 ecode/langs 联动要求模块资产在位（new-module 产物形态）
	seedEcodeAndLangs(t, root, "order")
	if shellContent != "" {
		if err := os.WriteFile(filepath.Join(root, "modules", "order", faceDir, "main.go"), []byte(shellContent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// writeFreshShell 在预建模块树里写 fresh 面壳（新前置校验要求面壳存在）。
func writeFreshShell(t *testing.T, root, module, faceDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "modules", module, faceDir), 0o755); err != nil {
		t.Fatal(err)
	}
	shell := strings.ReplaceAll(strings.ReplaceAll(freshShell, "order", module), "userapi", faceDir)
	if err := os.WriteFile(filepath.Join(root, "modules", module, faceDir, "main.go"), []byte(shell), 0o644); err != nil {
		t.Fatal(err)
	}
}

func genInfo() APIInfo {
	return APIInfo{
		Port:        "user",
		Module:      "order",
		Domain:      "product",
		Description: "商品管理",
		Endpoints: map[string]bool{
			"paginate": true, "create": true, "detail": true, "modify": true, "delete": true,
		},
	}
}

// TestMountFreshShell 新模块主旅程：gen-api 后面壳自动挂载（A2）——import 追加
// （单行 import 形态合并）、Register 调用落 NOTE 锚前、手改内容（ping 探针）零丢失、
// 改写后文件即 goimports 规范化形态。
func TestMountFreshShell(t *testing.T) {
	root := setupMountProject(t, freshShell)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("GenerateAPI 失败: %v", err)
	}

	shellPath := filepath.Join(root, "modules", "order", "userapi", "main.go")
	src, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)

	if !strings.Contains(s, `"server-api/modules/order/userapi/product"`) {
		t.Errorf("面壳应 import 域包:\n%s", s)
	}
	// 非注释行含 product.Register(protected)（V5 默认挂受保护组；fresh 面壳的
	// // product.Register 是注释示例，不算）
	mounted := false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(trimmed, "product.Register(protected)") {
			mounted = true
		}
	}
	if !mounted {
		t.Errorf("面壳 Register 体内应调用 product.Register(protected):\n%s", s)
	}
	// 手改内容零丢失（ping 探针原样保留）
	if !strings.Contains(s, `router.GET("/order/ping"`) {
		t.Errorf("面壳既有探针路由应原样保留:\n%s", s)
	}
	// 改写后即 goimports 规范化形态（imports.Process 幂等）
	processed, err := imports.Process(shellPath, src, nil)
	if err != nil {
		t.Fatalf("imports.Process 失败: %v", err)
	}
	if string(processed) != s {
		t.Errorf("改写后面壳应为 goimports 规范化形态:\n%s", s)
	}
}

// TestMountIdempotent 覆盖场景重跑：五文件覆盖、挂载跳过，面壳字节不变（无重复插入）。
func TestMountIdempotent(t *testing.T) {
	root := setupMountProject(t, freshShell)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("一跑失败: %v", err)
	}
	shellPath := filepath.Join(root, "modules", "order", "userapi", "main.go")
	first, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("二跑失败: %v", err)
	}
	second, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("重跑后面壳应字节不变（幂等）:\n一跑:\n%s\n二跑:\n%s", first, second)
	}
}

// TestMountMissingShell 模块无该面：报错指 add-face，且零目录残留（校验先于任何 MkdirAll）。
func TestMountMissingShell(t *testing.T) {
	root := setupMountProject(t, "") // 无面壳
	err := GenerateAPI(genInfo())
	if err == nil {
		t.Fatal("模块无 user 面壳应报错")
	}
	if !strings.Contains(err.Error(), "add-face") {
		t.Errorf("错误应指路 mooth add-face: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("modules", "order", "userapi", "product"),
		filepath.Join("modules", "order", "internal", "service", "user", "product"),
	} {
		if _, serr := os.Stat(filepath.Join(root, rel)); serr == nil {
			t.Errorf("报错后不得残留目录 %s", rel)
		}
	}
}

// TestMountMissingAnchor 锚缺失：报错含锚文本与手工挂载指引，产物已落盘不回滚。
func TestMountMissingAnchor(t *testing.T) {
	noAnchor := strings.Replace(freshShell,
		"	// NOTE: 域 Register 在此组合（受保护域收 protected；公开域收 router）\n	// product.Register(protected)\n", "", 1)
	if noAnchor == freshShell {
		t.Fatal("fixture 锚替换失败（测试自身缺陷）")
	}
	root := setupMountProject(t, noAnchor)
	err := GenerateAPI(genInfo())
	if err == nil {
		t.Fatal("锚缺失应报错")
	}
	if !strings.Contains(err.Error(), "域 Register 在此组合") || !strings.Contains(err.Error(), "手工挂载") {
		t.Errorf("错误应含锚文本与手工挂载指引: %v", err)
	}
	// 产物本身有效（挂载是最后一步，失败不回滚生成物）
	if _, serr := os.Stat(filepath.Join(root, "modules", "order", "userapi", "product", "router.go")); serr != nil {
		t.Errorf("域产物应已落盘（挂载失败不回滚）: %v", serr)
	}
}

// TestMountPackageNameConflict 同包名不同路径冲突：报错指路手工别名挂载。
func TestMountPackageNameConflict(t *testing.T) {
	conflict := strings.Replace(freshShell,
		`import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"
)`,
		`import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"

	product "server-api/modules/pay/userapi/product"
)`, 1)
	if conflict == freshShell {
		t.Fatal("fixture import 替换失败（测试自身缺陷）")
	}
	_ = setupMountProject(t, conflict)
	err := GenerateAPI(genInfo())
	if err == nil {
		t.Fatal("同包名冲突应报错")
	}
	if !strings.Contains(err.Error(), "包名冲突") {
		t.Errorf("错误应提示包名冲突: %v", err)
	}
}

// TestMountConflictIgnoresCommentedPaths 注释里的引号路径不得误报包名冲突
// （终审 Minor 2：检测曾扫全文件行，注释/字符串中的同尾段路径会误报）。
func TestMountConflictIgnoresCommentedPaths(t *testing.T) {
	src := `package userapi

import "github.com/gin-gonic/gin"

// 参照 "server-api/modules/pay/userapi/product" 的形态自建
func Register(router *gin.Engine) {
	// NOTE: 域 Register 在此组合
	// user.Register(router)
}
`
	if hasPackageNameConflict(src, "product", "server-api/modules/order/userapi/product") {
		t.Error("注释里的引号路径不应误报包名冲突")
	}

	withImport := strings.Replace(src,
		"// 参照 \"server-api/modules/pay/userapi/product\" 的形态自建",
		"product \"server-api/modules/pay/userapi/product\"", 1)
	if !hasPackageNameConflict(withImport, "product", "server-api/modules/order/userapi/product") {
		t.Error("合法 import 行的同尾段不同路径应报冲突")
	}
}

// TestMountAliasedImportBinding 用户给同路径 import 起了别名（终审 Minor 3）：
// 挂载须用绑定名（别名）调用，不得插入引用未定义的 domain 名。
func TestMountAliasedImportBinding(t *testing.T) {
	aliased := strings.Replace(freshShell,
		`import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"
)`,
		`import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"

	prod "server-api/modules/order/userapi/product"
)`, 1)
	if aliased == freshShell {
		t.Fatal("fixture import 替换失败（测试自身缺陷）")
	}
	root := setupMountProject(t, aliased)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("别名 import 场景应正常挂载: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)

	// 插入的调用用绑定名 prod（product 未定义——插 product.Register 是编译错误）
	boundCall := false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(trimmed, "prod.Register(protected)") {
			boundCall = true
		}
	}
	if !boundCall {
		t.Errorf("应插入绑定名调用 prod.Register(protected):\n%s", s)
	}
	if strings.Contains(s, "product.Register(router)") {
		t.Errorf("不得插入未定义名 product.Register(router)（别名场景绑定名是 prod）:\n%s", s)
	}

	// 幂等：别名调用已存在，二跑跳过
	first := src
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("二跑失败: %v", err)
	}
	second, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("别名场景重跑应幂等:\n一跑:\n%s\n二跑:\n%s", first, second)
	}
}

// TestMountV4ShellGate V5 门禁（Review Focus #1）：V4 形态面壳（无 protected
// 声明）→ 硬报错指路升级（含两行示例；不静默降级挂 router——fail-secure，
// 与 CORS 空 origins=拒绝对齐）。
func TestMountV4ShellGate(t *testing.T) {
	setupMountProject(t, v4Shell)
	err := GenerateAPI(genInfo())
	if err == nil {
		t.Fatalf("V4 面壳应触发门禁报错，实际 nil")
	}
	for _, want := range []string{"TEMPLATE_LAYOUT_V4", "protected :=", "account.Facade"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("报错应含 %q:\n%v", want, err)
		}
	}
}

// TestMountV4ShellMountedSkip（Review Focus #2）：V4 时期已手工挂载的域重跑
// → 幂等跳过（已挂载检测先行——不触发门禁、不升级，用户既定形态不动）。
func TestMountV4ShellMountedSkip(t *testing.T) {
	mountedShell := strings.Replace(v4Shell, "// user.Register(router)", "\tproduct.Register(router)", 1)
	root := setupMountProject(t, mountedShell)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("已挂载 V4 面壳应幂等跳过: %v", err)
	}
	shellPath := filepath.Join(root, "modules", "order", "userapi", "main.go")
	src, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(src), mountedShell; got != want {
		t.Errorf("幂等跳过应字节不变:\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

// TestMountPublicFlag --public 显式公开：V5 面壳挂裸 router。
func TestMountPublicFlag(t *testing.T) {
	root := setupMountProject(t, freshShell)
	info := genInfo()
	info.Public = true
	if err := GenerateAPI(info); err != nil {
		t.Fatalf("GenerateAPI 失败: %v", err)
	}
	shellPath := filepath.Join(root, "modules", "order", "userapi", "main.go")
	src, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	hasRouterMount, hasProtectedMount := false, false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(trimmed, "product.Register(router)") {
			hasRouterMount = true
		}
		if strings.Contains(trimmed, "product.Register(protected)") {
			hasProtectedMount = true
		}
	}
	if !hasRouterMount || hasProtectedMount {
		t.Errorf("--public 应挂 router 不挂 protected:\n%s", s)
	}
}

// TestMountV4ShellPublicGate 门禁 uniform（Review Focus #1）：V4 面壳 +
// --public 同样触发门禁（门禁是面壳形态检测，与旗标无关）。
func TestMountV4ShellPublicGate(t *testing.T) {
	setupMountProject(t, v4Shell)
	info := genInfo()
	info.Public = true
	if err := GenerateAPI(info); err == nil {
		t.Fatal("V4 + --public 同样应触发门禁报错")
	}
}

// TestMountV4ShellGateFaceHints 门禁升级示例的方法名正确性（终审 Important #1）：
// guardHint 曾对 openapi 面拼出 OpenapiAuthGuard()（facade 无此方法）——V4 存量
// 用户照抄「升级两行」必编译失败。三面的报错示例都须是可粘贴的完整正确调用。
func TestMountV4ShellGateFaceHints(t *testing.T) {
	cases := []struct{ port, faceDir, wantCall string }{
		{"user", "userapi", "account.Facade.UserGuard()"},
		{"admin", "adminapi", "account.Facade.AdminGuard()"},
		{"openapi", "openapi", "account.Facade.OpenapiAuth()"},
	}
	for _, c := range cases {
		t.Run(c.faceDir, func(t *testing.T) {
			shell := strings.ReplaceAll(v4Shell, "userapi", c.faceDir)
			setupMountProjectAt(t, shell, c.faceDir)
			info := genInfo()
			info.Port = c.port
			err := GenerateAPI(info)
			if err == nil {
				t.Fatalf("V4 面壳（%s）应触发门禁报错", c.faceDir)
			}
			if !strings.Contains(err.Error(), c.wantCall) {
				t.Errorf("门禁示例应含可粘贴的正确调用 %q:\n%v", c.wantCall, err)
			}
		})
	}
}

// TestMountRemovesPlaceholder 占位行的挂载期清理（终审 Minor #4）：
// 挂受保护组（Register(protected) 落位）后 `_ = protected` 占位与注释行一并
// 删除——protected 已有真实使用者，清理责任不留用户；--public 挂 router 时
// protected 仍无使用者，占位必须保留。
func TestMountRemovesPlaceholder(t *testing.T) {
	root := setupMountProject(t, freshShell)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("GenerateAPI 失败: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "_ = protected") {
		t.Errorf("挂受保护组后占位行应删除:\n%s", src)
	}
	if strings.Contains(string(src), "空组占位引用") {
		t.Errorf("占位注释行应随占位一并删除:\n%s", src)
	}
}

// TestMountPublicKeepsPlaceholder --public 挂裸 router：protected 仍无真实
// 使用者，占位保留（删了会编译红）。
func TestMountPublicKeepsPlaceholder(t *testing.T) {
	root := setupMountProject(t, freshShell)
	info := genInfo()
	info.Public = true // --public 显式挂裸 router
	if err := GenerateAPI(info); err != nil {
		t.Fatalf("GenerateAPI 失败: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "userapi", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "_ = protected") {
		t.Errorf("--public 挂载后占位应保留:\n%s", src)
	}
}
