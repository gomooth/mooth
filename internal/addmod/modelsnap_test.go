package addmod

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeModuleGoFile 测试夹具：向 root 下按斜杠相对路径落一个 Go 源文件。
func writeModuleGoFile(t *testing.T, root, rel, src string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeModelFile 测试夹具：向 root/internal/model/ 落一个 model 源文件。
func writeModelFile(t *testing.T, root, name, src string) {
	t.Helper()
	writeModuleGoFile(t, root, "internal/model/"+name, src)
}

// TestSnapshotModels 结构体字段集快照：字段名/类型/规范形 tag、嵌入字段、
// 非结构体声明忽略、同文件多结构体收集；键是结构体名。
func TestSnapshotModels(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "role.go", `package model

type Helper int

type Role struct {
	ID   int64  `+"`"+`gorm:"primaryKey"`+"`"+`
	Name string
	Extra
}

type Dept struct {
	ID int64
}
`)
	models, enums, codes, routes, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	if len(enums) != 0 || len(codes) != 0 || len(routes) != 0 {
		t.Fatalf("无 attr/ecode/router 时三类扩展快照应为空: %v %v %v", enums, codes, routes)
	}
	role, ok := models["Role"]
	if !ok {
		t.Fatalf("快照应以结构体名为键含 Role, 实得 %v", models)
	}
	if len(role) != 3 {
		t.Fatalf("Role 字段数 = %d, want 3", len(role))
	}
	wantTag := strconv.Quote(`gorm:"primaryKey"`)
	if role[0] != (StructField{Name: "ID", Type: "int64", Tag: wantTag}) {
		t.Fatalf("字段[0] = %+v, want {ID int64 %s}", role[0], wantTag)
	}
	if role[1] != (StructField{Name: "Name", Type: "string", Tag: ""}) {
		t.Fatalf("字段[1] = %+v, want {Name string 无tag}", role[1])
	}
	if role[2] != (StructField{Name: "Extra", Type: "Extra", Tag: ""}) {
		t.Fatalf("字段[2] = %+v, want 嵌入字段 {Extra Extra}", role[2])
	}
	if _, ok := models["Helper"]; ok {
		t.Fatal("非结构体声明不应入快照")
	}
	if dept, ok := models["Dept"]; !ok || len(dept) != 1 {
		t.Fatalf("同文件第二结构体 Dept 应入快照: %v", models)
	}
}

// TestSnapshotModelsKeyedByStructName 键是结构体名（跨文件聚合）：
// 两个文件各一个结构体 → 快照两个键，文件怎么拆不影响键。
func TestSnapshotModelsKeyedByStructName(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "role.go", "package model\n\ntype Role struct {\n\tID int64\n}\n")
	writeModelFile(t, root, "dept.go", "package model\n\ntype Dept struct {\n\tID int64\n}\n")
	models, _, _, _, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("快照应恰两个键（结构体名）, 实得 %v", models)
	}
	for _, name := range []string{"Role", "Dept"} {
		if _, ok := models[name]; !ok {
			t.Fatalf("快照应含键 %q: %v", name, models)
		}
	}
}

// TestSnapshotModelsRejectsDuplicateStruct 同名结构体出现在两个文件：
// 报错并指出两个文件名（键唯一性由快照保证，不能静默覆盖）。
func TestSnapshotModelsRejectsDuplicateStruct(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "role.go", "package model\n\ntype Role struct {\n\tID int64\n}\n")
	writeModelFile(t, root, "role_copy.go", "package model\n\ntype Role struct {\n\tID int64\n}\n")
	_, _, _, _, err := SnapshotModels(root)
	if err == nil {
		t.Fatal("同名结构体跨文件应报错")
	}
	for _, want := range []string{"role.go", "role_copy.go", "Role"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误应含 %q: %v", want, err)
		}
	}
}

// TestSnapshotSkipsTestFiles 测试文件不进快照：外部测试包（model_test）声明的
// 同名结构体、attr/ecode 测试文件里的类型与常量，都不入快照——重名硬错误
// 与快照内容都不该被测试侧声明触发。
func TestSnapshotSkipsTestFiles(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "role.go", "package model\n\ntype Role struct {\n\tID int64\n}\n")
	writeModelFile(t, root, "role_test.go", "package model_test\n\ntype Role struct {\n\tID int64\n}\n")
	writeModuleGoFile(t, root, "internal/attr/attr.go", "package attr\n\ntype State int\n\nconst (\n\tStateOn State = iota + 1\n)\n")
	writeModuleGoFile(t, root, "internal/attr/attr_test.go", "package attr_test\n\ntype State int\n\nconst (\n\tStateOff State = 9\n)\n")
	writeModuleGoFile(t, root, "internal/ecode/ecode.go", "package ecode\n\nconst CodeA = 101001\n")
	writeModuleGoFile(t, root, "internal/ecode/ecode_test.go", "package ecode_test\n\nconst CodeA = 999999\n")
	models, enums, codes, _, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("测试文件不应触发重名错误: %v", err)
	}
	role := models["Role"]
	if len(models) != 1 || len(role) != 1 || role[0].Name != "ID" {
		t.Fatalf("模型快照应只含 role.go 的 Role: %v", models)
	}
	if len(enums) != 1 {
		t.Fatalf("枚举快照应恰一个类型: %v", enums)
	}
	if got := enums["State"]; len(got) != 1 || got[0] != "StateOn" {
		t.Fatalf("枚举快照不应含测试文件取值: %v", enums)
	}
	if len(codes) != 1 || codes["CodeA"] != "101001" {
		t.Fatalf("码快照不应含测试文件常量: %v", codes)
	}
}

// TestSnapshotEnumsCodesRoutes 三类扩展快照提取锚：attr 枚举（显式类型 +
// iota 继承）、ecode 错误码（const 字面量与构造调用首参）、router.go 路由
// 注册（每次注册一条，元素=动词+路径）；非 router 文件不提取路由。
func TestSnapshotEnumsCodesRoutes(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "thing.go", "package model\n\ntype Thing struct {\n\tID int64\n}\n")
	writeModuleGoFile(t, root, "internal/attr/attr.go", `package attr

type Color int

const (
	ColorRed Color = iota + 1 // 红
	ColorGreen
	ColorBlue
)

type Size string

const (
	SizeSmall Size = "s"
	SizeBig   Size = "b"
)

const NotAnEnum = 99
`)
	writeModuleGoFile(t, root, "internal/ecode/ecode.go", `package ecode

const CodeOldStyle = 101001

var (
	CodeNewStyle    = xcode.NewWithMessage(101002, "x")
	CodeWithStatus  = xcode.NewWithHTTPStatus(101003, http.StatusBadRequest, "y")
	NotANumberFirst = xcode.NewWithHTTPStatus(http.StatusBadRequest, 101004, "z")
)
`)
	writeModuleGoFile(t, root, "adminapi/things/router.go", `package things

func Register(router gin.IRouter) {
	ra := router.Group("/things")
	{
		ra.GET("", api.Paginate)
		ra.POST("", api.Create)
		ra.GET("/:id", api.Detail)
		ra.DELETE("/:id", api.Delete)
	}
	router.ANY("/any", api.Any)
	router.HEAD("/health", api.Health)
	// ra.PUT("/in-comment", api.No) —— 注释不提取
}
`)
	writeModuleGoFile(t, root, "internal/service/thing.go", `package service

func fetch(c client) {
	c.Get("http://example.com/x") // 非 router 文件的路由形调用不提取
}
`)
	_, enums, codes, routes, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	if got := enums["Color"]; len(got) != 3 || got[0] != "ColorRed" || got[2] != "ColorBlue" {
		t.Fatalf("Color 取值应按声明序三条, 实得 %v", got)
	}
	if got := enums["Size"]; len(got) != 2 || got[0] != "SizeSmall" || got[1] != "SizeBig" {
		t.Fatalf("Size 取值应按声明序两条, 实得 %v", got)
	}
	if _, ok := enums["NotAnEnum"]; ok {
		t.Fatalf("无类型的散常量不应入枚举快照: %v", enums)
	}
	if len(enums) != 2 {
		t.Fatalf("枚举快照应恰两个类型, 实得 %v", enums)
	}
	if got := codes["CodeOldStyle"]; got != "101001" {
		t.Fatalf("const 字面量码: %q", got)
	}
	if got := codes["CodeNewStyle"]; got != "101002" {
		t.Fatalf("构造调用首参码: %q", got)
	}
	if got := codes["CodeWithStatus"]; got != "101003" {
		t.Fatalf("NewWithHTTPStatus 首参码: %q", got)
	}
	if got, ok := codes["NotANumberFirst"]; ok {
		t.Fatalf("首参非数值的调用不应入码快照: %q %v", got, codes)
	}
	if len(codes) != 3 {
		t.Fatalf("码快照应恰三条, 实得 %v", codes)
	}
	wantRoutes := []string{`ANY "/any"`, `DELETE "/:id"`, `GET ""`, `GET "/:id"`, `HEAD "/health"`, `POST ""`}
	if len(routes) != len(wantRoutes) {
		t.Fatalf("路由应 %v（每次注册一条，排序）, 实得 %v", wantRoutes, routes)
	}
	for i, w := range wantRoutes {
		if routes[i] != w {
			t.Fatalf("路由[%d] = %q, want %q（全量 %v）", i, routes[i], w, routes)
		}
	}
}

// TestSnapshotRoutesKeepsEveryRegistration 路由快照不去重：同一路径下的每个
// 动词、多个面里的同名注册各记一条（元素=动词+路径）——删掉单个动词、或
// 多个面里删掉单个面的注册，才能在升级闸上现形。
func TestSnapshotRoutesKeepsEveryRegistration(t *testing.T) {
	root := t.TempDir()
	writeModuleGoFile(t, root, "adminapi/roles/router.go", `package roles

func Register(router gin.IRouter) {
	ra := router.Group("/roles")
	{
		ra.GET("", api.Paginate)
		ra.POST("", api.Create)
		ra.GET("/:id", api.Detail)
		ra.PUT("/:id", api.Update)
		ra.DELETE("/:id", api.Delete)
	}
}
`)
	writeModuleGoFile(t, root, "userapi/roles/router.go", `package rolesuser

func Register(router gin.IRouter) {
	router.GET("", api.Paginate)
}
`)
	_, _, _, routes, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	want := []string{`DELETE "/:id"`, `GET ""`, `GET ""`, `GET "/:id"`, `POST ""`, `PUT "/:id"`}
	if len(routes) != len(want) {
		t.Fatalf("每次注册应各记一条, want %v, 实得 %v", want, routes)
	}
	for i, w := range want {
		if routes[i] != w {
			t.Fatalf("路由[%d] = %q, want %q（全量 %v）", i, routes[i], w, routes)
		}
	}
}

// TestSnapshotEnumsCodesRoutesEmptyDirs 无 attr/ecode 目录、无 router 文件：
// 三类快照为空零错误。
func TestSnapshotEnumsCodesRoutesEmptyDirs(t *testing.T) {
	root := t.TempDir()
	models, enums, codes, routes, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("空模块应零错误: %v", err)
	}
	if len(models) != 0 || len(enums) != 0 || len(codes) != 0 || len(routes) != 0 {
		t.Fatalf("空模块快照应全空: %v %v %v %v", models, enums, codes, routes)
	}
}

// TestSnapshotModelsNoModelDir 无 model 目录：模型快照空零错误。
func TestSnapshotModelsNoModelDir(t *testing.T) {
	models, _, _, _, err := SnapshotModels(t.TempDir())
	if err != nil {
		t.Fatalf("无 model 目录应零错误: %v", err)
	}
	if len(models) != 0 {
		t.Fatalf("空快照期望, 实得 %v", models)
	}
}

// TestSnapshotModelsSyntaxError 单文件语法错：报错而非静默跳过。
func TestSnapshotModelsSyntaxError(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "bad.go", "package model\n\ntype X struct {\n")
	if _, _, _, _, err := SnapshotModels(root); err == nil {
		t.Fatal("语法错应报错")
	}
}

// TestSnapshotSkipsEnumPlaceholderAndPairsNamesWithValues 枚举 iota 块的 _ 占位
// 不是取值，不进快照；多名声明（var A, B = 101001, 101002）按位置取值，
// 不得把首值安给所有名字。
func TestSnapshotSkipsEnumPlaceholderAndPairsNamesWithValues(t *testing.T) {
	root := t.TempDir()
	writeModuleGoFile(t, root, "internal/attr/attr.go", `package attr

type Color int

const (
	ColorRed Color = iota + 1
	_
	ColorBlue
)
`)
	writeModuleGoFile(t, root, "internal/ecode/ecode.go", `package ecode

var (
	CodeA, CodeB = 101001, 101002
)
`)
	_, enums, codes, _, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	if len(enums["Color"]) != 2 || enums["Color"][0] != "ColorRed" || enums["Color"][1] != "ColorBlue" {
		t.Fatalf("Color 取值应恰两条且跳过占位 _, 实得 %v", enums["Color"])
	}
	if got := codes["CodeA"]; got != "101001" {
		t.Errorf("多名声明的首个名字应取首值, 实得 %q", got)
	}
	if got := codes["CodeB"]; got != "101002" {
		t.Errorf("多名声明的第二个名字应按位置取值, 实得 %q", got)
	}
}
