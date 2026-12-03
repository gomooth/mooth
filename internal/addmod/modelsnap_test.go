package addmod

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// writeModelFile 测试夹具：向 root/internal/model/ 落一个 model 源文件。
func writeModelFile(t *testing.T, root, name, src string) {
	t.Helper()
	dir := filepath.Join(root, "internal", "model")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSnapshotModels 结构体字段集快照：字段名/类型/规范形 tag、嵌入字段、
// 非结构体声明忽略、多结构体收集、文件键为斜杠相对路径。
func TestSnapshotModels(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "role.go", `package model

type Helper int

type Role struct {
	ID   int64  `+"`gorm:\"primaryKey\"`"+`
	Name string
	Extra
}

type Dept struct {
	ID int64
}
`)
	snap, err := SnapshotModels(root)
	if err != nil {
		t.Fatalf("SnapshotModels 报错: %v", err)
	}
	role, ok := snap["internal/model/role.go"]["Role"]
	if !ok {
		t.Fatalf("快照应含 role.go 的 Role, 实得 %v", snap)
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
	if _, ok := snap["internal/model/role.go"]["Helper"]; ok {
		t.Fatal("非结构体声明不应入快照")
	}
	if dept, ok := snap["internal/model/role.go"]["Dept"]; !ok || len(dept) != 1 {
		t.Fatalf("同文件第二结构体 Dept 应入快照: %v", snap)
	}
}

// TestSnapshotModelsNoModelDir 无 model 目录：空快照零错误。
func TestSnapshotModelsNoModelDir(t *testing.T) {
	snap, err := SnapshotModels(t.TempDir())
	if err != nil {
		t.Fatalf("无 model 目录应零错误: %v", err)
	}
	if len(snap) != 0 {
		t.Fatalf("空快照期望, 实得 %v", snap)
	}
}

// TestSnapshotModelsSyntaxError 单文件语法错：报错而非静默跳过。
func TestSnapshotModelsSyntaxError(t *testing.T) {
	root := t.TempDir()
	writeModelFile(t, root, "bad.go", "package model\n\ntype X struct {\n")
	if _, err := SnapshotModels(root); err == nil {
		t.Fatal("语法错应报错")
	}
}
