package upmod

import (
	"fmt"
	"sort"

	"github.com/gomooth/mooth/internal/addmod"
)

// BreakingChanges 破坏闸对拍：旧版（装时基线）字段集 vs 新版字段集。
// 破坏判据（宁严勿松——误报成本=走人工路径，漏报成本=运行时数据错位）：
//   - 旧有新无：结构体或字段被删除/改名
//   - 既有字段 Type 或 Tag 变化
//
// 新增结构体/字段放行（AutoMigrate 幂等补列）。返回人读中文行；
// 空切片=非破坏。
func BreakingChanges(base, target addmod.ModelSnapshot) []string {
	var breaking []string
	for _, file := range sortedKeys(base) {
		for _, structName := range sortedStructs(base[file]) {
			targetFile, ok := target[file]
			if !ok {
				breaking = append(breaking, fmt.Sprintf("%s 结构体 %s 整体缺失（文件被删/改名/移动）", file, structName))
				continue
			}
			targetFields, ok := targetFile[structName]
			if !ok {
				breaking = append(breaking, fmt.Sprintf("%s 结构体 %s 被删除或改名", file, structName))
				continue
			}
			for _, f := range base[file][structName] {
				t, ok := findField(targetFields, f.Name)
				if !ok {
					breaking = append(breaking, fmt.Sprintf("%s %s.%s 字段被删除或改名", file, structName, f.Name))
					continue
				}
				if t.Type != f.Type {
					breaking = append(breaking, fmt.Sprintf("%s %s.%s 字段类型 %s → %s", file, structName, f.Name, f.Type, t.Type))
				}
				if t.Tag != f.Tag {
					breaking = append(breaking, fmt.Sprintf("%s %s.%s 字段 tag 变化（含列名/索引变更）", file, structName, f.Name))
				}
			}
		}
	}
	return breaking
}

// findField 按字段名查（快照保序但查名即可）。
func findField(fields []addmod.StructField, name string) (addmod.StructField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return addmod.StructField{}, false
}

// sortedKeys 确定性输出序。
func sortedKeys(m addmod.ModelSnapshot) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedStructs(m map[string][]addmod.StructField) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
