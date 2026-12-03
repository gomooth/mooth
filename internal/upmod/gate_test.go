package upmod

import (
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// gateBase 旧版字段集：role.go 两个结构体。
func gateBase() addmod.ModelSnapshot {
	return addmod.ModelSnapshot{
		"internal/model/role.go": {
			"Role": {
				{Name: "ID", Type: "int64", Tag: "\"gorm:\"primaryKey\"\""},
				{Name: "Name", Type: "string"},
			},
			"Dept": {
				{Name: "ID", Type: "int64"},
			},
		},
	}
}

// TestBreakingChangesAdditive 新增字段/新增结构体：放行（空）。
func TestBreakingChangesAdditive(t *testing.T) {
	target := gateBase()
	target["internal/model/role.go"]["Role"] = append(target["internal/model/role.go"]["Role"], addmod.StructField{Name: "Remark", Type: "string"})
	target["internal/model/role.go"]["Tag"] = []addmod.StructField{{Name: "ID", Type: "int64"}}
	if got := BreakingChanges(gateBase(), target); len(got) != 0 {
		t.Fatalf("新增应放行: %v", got)
	}
}

// TestBreakingChangesFieldRemoved 删字段：一条破坏行（含结构体与字段名）。
func TestBreakingChangesFieldRemoved(t *testing.T) {
	target := gateBase()
	target["internal/model/role.go"]["Role"] = target["internal/model/role.go"]["Role"][:1]
	got := BreakingChanges(gateBase(), target)
	if len(got) != 1 {
		t.Fatalf("删 Name 应恰一条: %v", got)
	}
}

// TestBreakingChangesFieldRenamed 改名=旧有新无：旧名破坏行。
func TestBreakingChangesFieldRenamed(t *testing.T) {
	target := gateBase()
	target["internal/model/role.go"]["Role"] = []addmod.StructField{
		{Name: "ID", Type: "int64", Tag: "\"gorm:\"primaryKey\"\""},
		{Name: "Title", Type: "string"}, // Name → Title
	}
	got := BreakingChanges(gateBase(), target)
	if len(got) != 1 || !strings.Contains(got[0], "Name") {
		t.Fatalf("改名应报旧名 Name: %v", got)
	}
}

// TestBreakingChangesTypeChange 同名异型：破坏。
func TestBreakingChangesTypeChange(t *testing.T) {
	target := gateBase()
	target["internal/model/role.go"]["Role"] = []addmod.StructField{
		{Name: "ID", Type: "string", Tag: "\"gorm:\"primaryKey\"\""},
		{Name: "Name", Type: "string"},
	}
	got := BreakingChanges(gateBase(), target)
	if len(got) != 1 || !strings.Contains(got[0], "ID") {
		t.Fatalf("ID 类型变化应破坏: %v", got)
	}
}

// TestBreakingChangesTagChange 同名同型异 tag：破坏（宁严勿松）。
func TestBreakingChangesTagChange(t *testing.T) {
	target := gateBase()
	target["internal/model/role.go"]["Role"] = []addmod.StructField{
		{Name: "ID", Type: "int64", Tag: "\"gorm:\"index\"\""},
		{Name: "Name", Type: "string"},
	}
	got := BreakingChanges(gateBase(), target)
	if len(got) != 1 {
		t.Fatalf("tag 变化应恰一条破坏: %v", got)
	}
}

// TestBreakingChangesStructRemoved 结构体整体删除：破坏。
func TestBreakingChangesStructRemoved(t *testing.T) {
	target := gateBase()
	delete(target["internal/model/role.go"], "Dept")
	got := BreakingChanges(gateBase(), target)
	if len(got) != 1 || !strings.Contains(got[0], "Dept") {
		t.Fatalf("结构体删除应报 Dept: %v", got)
	}
}

// TestBreakingChangesFileRemoved 文件级缺失（含改名/移动）：该文件全部结构体破坏。
func TestBreakingChangesFileRemoved(t *testing.T) {
	target := addmod.ModelSnapshot{
		"internal/model/role2.go": gateBase()["internal/model/role.go"],
	}
	got := BreakingChanges(gateBase(), target)
	if len(got) != 2 {
		t.Fatalf("文件改名应报旧文件两结构体: %v", got)
	}
}

// TestBreakingChangesEmptyTarget 目标空快照（模型全删）：全破坏。
func TestBreakingChangesEmptyTarget(t *testing.T) {
	got := BreakingChanges(gateBase(), addmod.ModelSnapshot{})
	if len(got) != 2 {
		t.Fatalf("全删应两条: %v", got)
	}
}
