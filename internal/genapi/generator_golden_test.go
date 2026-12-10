package genapi

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// updateGolden 为真时把生成结果写回快照文件（go test -args -update-golden），
// 否则逐字节比对。旗标只在 genapi、genrepo 两包注册：整仓
// go test ./... -args -update-golden 会因其余包不认识该旗标而报错，须按包运行。
var updateGolden = flag.Bool("update-golden", false, "把生成结果写回 testdata/golden 下的快照文件")

// goldenDir 生成结果快照目录（绝对路径：用例会切换工作目录）。
var goldenDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return filepath.Join(dir, "testdata", "golden")
}()

// seedEcodeAndLangs 预建模块联动资产（new-module 产物形态）：internal/ecode/ecode.go
// 与 langs/{zh-CN,en-US}.json（gen-api 联动的目标文件，GenerateAPI E2E 必备）。
func seedEcodeAndLangs(t *testing.T, root, module string) {
	t.Helper()
	ecodeDir := filepath.Join(root, "modules", module, "internal", "ecode")
	if err := os.MkdirAll(ecodeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ecodeDir, "ecode.go"), []byte(
		"// Package ecode "+module+" 模块私有错误码。\npackage ecode\n\nimport \"github.com/gomooth/xerror/xcode\"\n\n// NOTE: 模块业务错误码\nvar OrderInternalError = xcode.NewWithMessage(700001, \""+module+" 模块内部错误\")\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	langsDir := filepath.Join(root, "modules", module, "langs")
	if err := os.MkdirAll(langsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for lang, msg := range map[string]string{"zh-CN": "订单模块内部错误", "en-US": "order module internal error"} {
		if err := os.WriteFile(filepath.Join(langsDir, lang+".json"), []byte("{\n  \"700001\": \""+msg+"\"\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGenerateAPITargetsModuleLayout apigen 输出必须全部落在新模块结构内（Review Focus #5：
// 旧 internal/app/... 路径不得残留）——controller/request/response/service 落域子目录
// 与能力包子目录，route 落域包 router.go（域内聚布局，TEMPLATE_LAYOUT_V3）。
// ecode/langs 联动断言（域 NotFound 码 + 词条自动登记）。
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
		// 可跑骨架：create/modify 均接线 Validate（bind 后即调），无 TODO 留痕
		if n := strings.Count(src, "in.Validate()"); n != 2 {
			t.Errorf("controller create/modify 应各接线一处 in.Validate()，实际 %d 处:\n%s", n, src)
		}
		if strings.Contains(src, "// TODO: 请求校验") {
			t.Errorf("controller 不应残留请求校验 TODO（已由 Validate 接线取代）:\n%s", src)
		}
	} else {
		t.Errorf("读 controller 失败: %v", err)
	}

	request, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "service", "user", "product", "request.go"))
	if err == nil {
		src := string(request)
		// 可跑骨架：Validate 空实现 return nil（无字段=无校验），产物无 xerror 依赖
		if strings.Contains(src, "xerror.New(\"not implement\")") {
			t.Errorf("request 不应残留 not implement 炸点（空实现 return nil）:\n%s", src)
		}
		if strings.Contains(src, "xerror") {
			t.Errorf("request 不应依赖 xerror（not implement 消除后无引用）:\n%s", src)
		}
		if !strings.Contains(src, "return nil") {
			t.Errorf("request Validate 应为可跑空实现 return nil:\n%s", src)
		}
	} else {
		t.Errorf("读 request 失败: %v", err)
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
		// ecode 联动示范：First 查不到路径给 WithXCode 正确姿势（注释形态，
		// 真实代码会让骨架不可跑），码由 gen-api 联动登记
		if !strings.Contains(src, "ecode.ProductNotFound") {
			t.Errorf("service First 应含模块 ecode 示范注释:\n%s", src)
		}
		if !strings.Contains(src, "xerror.WithXCode(ecode.ProductNotFound)") {
			t.Errorf("service 示范应含 WithXCode 调用形态:\n%s", src)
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

	// ecode/langs 联动：域 NotFound 码与词条自动登记（幂等资产追加）
	ecode, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "ecode", "ecode.go"))
	if err == nil {
		src := string(ecode)
		if !strings.Contains(src, `var ProductNotFound = xcode.NewWithMessage(700002, "记录不存在")`) {
			t.Errorf("ecode.go 应联动追加 ProductNotFound 700002:\n%s", src)
		}
		if !strings.Contains(src, "var OrderInternalError") {
			t.Errorf("ecode.go 既有码应保留:\n%s", src)
		}
	} else {
		t.Errorf("读 ecode.go 失败: %v", err)
	}
	for _, lang := range []string{"zh-CN", "en-US"} {
		data, err := os.ReadFile(filepath.Join(root, "modules", "order", "langs", lang+".json"))
		if err != nil {
			t.Errorf("读 %s.json 失败: %v", lang, err)
			continue
		}
		if !strings.Contains(string(data), `"700002"`) {
			t.Errorf("langs/%s.json 应联动插入词条 700002:\n%s", lang, data)
		}
		if !strings.Contains(string(data), `"700001"`) {
			t.Errorf("langs/%s.json 既有词条应保留:\n%s", lang, data)
		}
	}
}

// TestGenerateAPIEcodeLinkIdempotent 同域重跑（含端点集合变化——去掉 detail）
// 联动零重复追加、码号不漂移（Review Focus #3：无条件追加裁定下幂等语义最简）。
func TestGenerateAPIEcodeLinkIdempotent(t *testing.T) {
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

	full := genInfo()
	if err := GenerateAPI(full); err != nil {
		t.Fatalf("一跑失败: %v", err)
	}
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, rel := range []string{
			filepath.Join("modules", "order", "internal", "ecode", "ecode.go"),
			filepath.Join("modules", "order", "langs", "zh-CN.json"),
			filepath.Join("modules", "order", "langs", "en-US.json"),
		} {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatal(err)
			}
			out[rel] = string(data)
		}
		return out
	}
	afterFirst := snapshot()

	// 二跑（同端点集）：零变化
	if err := GenerateAPI(full); err != nil {
		t.Fatalf("二跑失败: %v", err)
	}
	for rel, want := range afterFirst {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("重跑应零变化 %s:\n--- 一跑 ---\n%s--- 二跑 ---\n%s", rel, want, data)
		}
	}

	// 三跑（去掉 detail 端点）：NotFound 不删也不重复加（无条件追加裁定）
	// 端点集合变化后域文件与生成结果不同，须确认覆盖才会重写
	partial := genInfo()
	delete(partial.Endpoints, "detail")
	partial.Force = true
	if err := GenerateAPI(partial); err != nil {
		t.Fatalf("三跑失败: %v", err)
	}
	for rel, want := range afterFirst {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Errorf("端点集合变化重跑应零变化 %s:\n--- 全端点 ---\n%s--- 去detail ---\n%s", rel, want, data)
		}
	}
}

// TestGenerateAPIEcodeLinkMissingFiles 模块联动资产缺失的分叉语义：ecode.go
// 缺失且无 README 号段声明可依 → 报错指路；langs 缺失 → 连带创建两语言骨架
// 后生成成功（既有 ecode.go 的场景走码侧正常追加）。
// 时 GenerateAPI 报错指路（联动资产是 new-module 产物恒有项，缺失即手删，指路
// 不静默创建——与 I3 孤儿树哲学一致）。
func TestGenerateAPIEcodeLinkMissingFiles(t *testing.T) {
	newRoot := func(t *testing.T, seedEcode, seedLangs bool) string {
		root := t.TempDir()
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(root); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(wd) })
		if err := os.MkdirAll(filepath.Join(root, "modules", "order", "userapi"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFreshShell(t, root, "order", "userapi")
		if seedEcode || seedLangs {
			seedEcodeAndLangs(t, root, "order")
			if !seedEcode {
				if err := os.RemoveAll(filepath.Join(root, "modules", "order", "internal", "ecode")); err != nil {
					t.Fatal(err)
				}
			}
			if !seedLangs {
				if err := os.RemoveAll(filepath.Join(root, "modules", "order", "langs")); err != nil {
					t.Fatal(err)
				}
			}
		}
		return root
	}

	t.Run("无 ecode.go", func(t *testing.T) {
		newRoot(t, false, false)
		err := GenerateAPI(genInfo())
		if err == nil || !strings.Contains(err.Error(), "ecode.go") {
			t.Fatalf("无 ecode.go 应报错指路，实际: %v", err)
		}
	})
	t.Run("无 langs 目录", func(t *testing.T) {
		root := newRoot(t, true, false)
		err := GenerateAPI(genInfo())
		if err != nil {
			t.Fatalf("无 langs 应连带创建两语言骨架（新语义），实际报错: %v", err)
		}
		for _, lang := range []string{"zh-CN", "en-US"} {
			if _, statErr := os.Stat(filepath.Join(root, "modules", "order", "langs", lang+".json")); statErr != nil {
				t.Fatalf("语言文件 %s 应连带创建: %v", lang, statErr)
			}
		}
	})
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

// planController 渲染控制器，返回落盘内容（已格式化，不写盘）。
func planController(t *testing.T, info APIInfo) string {
	t.Helper()

	info, err := prepareInfo(info)
	if err != nil {
		t.Fatalf("生成参数无效: %v", err)
	}
	root := t.TempDir()
	writeFreshShell(t, root, info.Module, info.FaceDir)
	t.Chdir(root)

	plans, err := PlanFiles(info)
	if err != nil {
		t.Fatalf("PlanFiles 失败: %v", err)
	}
	suffix := filepath.Join(info.FaceDir, info.Domain, "controller.go")
	for _, plan := range plans {
		if strings.HasSuffix(plan.Path, suffix) {
			return plan.Content
		}
	}
	t.Fatalf("生成清单里没有控制器 %s: %v", suffix, pathsOf(plans))
	return ""
}

// assertGolden 生成结果与快照逐字节一致；-update-golden 时改写快照。
func assertGolden(t *testing.T, path, got string) {
	t.Helper()

	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("已更新快照 %s", path)
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读快照失败 %s: %v", path, err)
	}
	if string(want) != got {
		t.Errorf("生成结果与快照不一致: %s\n--- 快照 ---\n%s\n--- 生成 ---\n%s", path, want, got)
	}
}

// TestControllerPassesRequestContext 生成的控制器调用服务层时传请求自身的
// 上下文：对 svc.Service 的每次调用，第一个实参都是 gin 上下文的
// Request.Context()，没有把 *gin.Context 直接传给服务层的调用。
func TestControllerPassesRequestContext(t *testing.T) {
	info := genInfo()
	src := planController(t, info)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "controller.go", src, 0)
	if err != nil {
		t.Fatalf("生成的控制器不是合法的 Go 源码: %v\n%s", err, src)
	}

	var problems []string
	calls := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}

		ginParam := ""
		for _, field := range fn.Type.Params.List {
			if types.ExprString(field.Type) == "*gin.Context" {
				ginParam = field.Names[0].Name
			}
		}
		if ginParam == "" {
			problems = append(problems, fmt.Sprintf("%s 的形参里没有 *gin.Context", fn.Name.Name))
			continue
		}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || types.ExprString(sel.X) != "new(svc.Service)" {
				return true
			}
			calls++
			where := fset.Position(call.Pos())

			for _, arg := range call.Args {
				if types.ExprString(arg) == ginParam {
					problems = append(problems, fmt.Sprintf("%s: 把 *gin.Context 直接传给了服务层: %s", where, types.ExprString(call)))
				}
			}
			got := "（无实参）"
			if len(call.Args) > 0 {
				got = types.ExprString(call.Args[0])
			}
			if want := ginParam + ".Request.Context()"; got != want {
				problems = append(problems, fmt.Sprintf("%s: 调用服务层的第一个实参应是 %s，实际是 %s", where, want, got))
			}
			return true
		})
	}
	if calls != len(info.Endpoints) {
		problems = append(problems, fmt.Sprintf("每个端点应各调用服务层一次，共 %d 处，实际 %d 处", len(info.Endpoints), calls))
	}
	if len(problems) > 0 {
		t.Errorf("%s\n生成的控制器:\n%s", strings.Join(problems, "\n"), src)
	}
}

// TestGenerateAPIControllerGolden 全端点控制器的生成结果与快照逐字节一致。
func TestGenerateAPIControllerGolden(t *testing.T) {
	assertGolden(t, filepath.Join(goldenDir, "controller.go"), planController(t, genInfo()))
}

// TestGenerateAPIPrintsEndpointsInDeclaredOrder 「支持的端点」的打印顺序是端点
// 的声明顺序（paginate、create、detail、modify、delete——与模板声明顺序一致），
// 不随 map 遍历顺序漂移。
func TestGenerateAPIPrintsEndpointsInDeclaredOrder(t *testing.T) {
	setupOverwriteProject(t)

	out := captureGenStdout(t, func() {
		if err := GenerateAPI(genInfo()); err != nil {
			t.Errorf("GenerateAPI 失败: %v", err)
		}
	})
	if want := "支持的端点: [paginate create detail modify delete]\n"; !strings.Contains(out, want) {
		t.Errorf("输出应含 %q，实际:\n%s", want, out)
	}

	read := genInfo()
	read.Domain = "tag"
	read.Endpoints = map[string]bool{"paginate": true, "detail": true}
	out = captureGenStdout(t, func() {
		if err := GenerateAPI(read); err != nil {
			t.Errorf("GenerateAPI 失败: %v", err)
		}
	})
	if want := "支持的端点: [paginate detail]\n"; !strings.Contains(out, want) {
		t.Errorf("输出应含 %q，实际:\n%s", want, out)
	}
}

// TestGetEndpointNamesStable 端点名称列表每次生成都按声明顺序给出（map 遍历
// 顺序每次不同，重复调用取遍历漂移）。
func TestGetEndpointNamesStable(t *testing.T) {
	all := map[string]bool{"paginate": true, "create": true, "detail": true, "modify": true, "delete": true}
	want := []string{"paginate", "create", "detail", "modify", "delete"}
	for i := 0; i < 50; i++ {
		if got := getEndpointNames(all); !reflect.DeepEqual(got, want) {
			t.Fatalf("第 %d 次端点顺序漂移: %v", i+1, got)
		}
	}
	// 未启用的端点不列出
	partial := map[string]bool{"delete": true, "paginate": true}
	if got, want := getEndpointNames(partial), []string{"paginate", "delete"}; !reflect.DeepEqual(got, want) {
		t.Errorf("部分端点顺序 = %v，期望 %v", got, want)
	}
	// 声明顺序表之外的端点排在已知端点之后，按名称排序（输出不随 map 遍历漂移）
	extra := map[string]bool{"zzz": true, "detail": true, "aaa": true}
	if got, want := getEndpointNames(extra), []string{"detail", "aaa", "zzz"}; !reflect.DeepEqual(got, want) {
		t.Errorf("表外端点顺序 = %v，期望 %v", got, want)
	}
}

// TestGenerateAPINoDoneBanner 生成器不打印「生成完成」：完成提示归命令层，在收尾
// 自检通过之后打印一次（生成器与命令层各打印一次时，同一条命令的输出里会出现
// 两遍）。
func TestGenerateAPINoDoneBanner(t *testing.T) {
	setupOverwriteProject(t)

	out := captureGenStdout(t, func() {
		if err := GenerateAPI(genInfo()); err != nil {
			t.Errorf("GenerateAPI 失败: %v", err)
		}
	})
	if got := strings.Count(out, "生成完成"); got != 0 {
		t.Errorf("生成器输出不应含「生成完成」，实际 %d 处:\n%s", got, out)
	}
}
