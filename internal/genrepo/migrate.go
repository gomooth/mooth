package genrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/anchor"
	"github.com/gomooth/mooth/internal/importfmt"
)

// migrationEntry 迁移登记项（A3：gen-repo 表循环收集，循环后统一登记进
// modules/<m>/migrate.go 的 tables map——表注释来自 DDL COMMENT）。
type migrationEntry struct {
	StructName   string
	TableComment string
}

// registerMigrations A3：gen-repo 五件套落盘后自动登记迁移——model import 解注释
// （首个表）+ tables 锚前批量追加模型行。幂等：同 StructName 跳过（--overwrite
// 二跑安全）；锚缺失报错给出应插入的行文本（复制即用），绝不猜；migrate.go 缺失
// （非 new-module 产物）报错指路。路径相对项目根（与 GenerateRepositoryMultiDB
// 同风格——调用方保证工作目录即项目根）。
func registerMigrations(module string, entries []migrationEntry) error {
	path := filepath.Join("modules", module, "migrate.go")
	src, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("模块 %s 缺少 migrate.go（mooth new-module 产物应含此文件），%d 张表须手工登记进 tables map", module, len(entries))
	}
	orig := string(src)

	// import 解注释：注释行解为裸 import（裸行已存在则原样）
	uncommented := uncommentModelImport(orig, module)

	// 收集未登记 entry（同 StructName 跳过——幂等）
	pending := make([]migrationEntry, 0, len(entries))
	for _, e := range entries {
		if containsRegisteredLine(uncommented, "&model."+e.StructName+"{}:") {
			continue
		}
		pending = append(pending, e)
	}
	if len(pending) == 0 {
		if uncommented == orig {
			fmt.Println("迁移已登记，跳过: " + path)
			return nil
		}
		// 半手工状态：tables 已手登记（锚被替换）、import 仍注释——只解开
		// import，不插入空块、无「0 表」
		formatted, err := importfmt.Process(path, []byte(uncommented))
		if err != nil {
			return fmt.Errorf("%s 解开 import 后格式化失败（校验拒写，未落盘）: %w", path, err)
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return fmt.Errorf("写入 %s 失败: %w", path, err)
		}
		fmt.Printf("已解开 model import（无新表登记）: %s\n", path)
		return nil
	}

	// 锚前批量插入（多表一次插入；newmod 系锚为「加在此处之前」语义）
	block := buildMigrationBlock(pending)
	mounted, ok := anchor.InsertBefore(uncommented, block, "// NOTE: 新表在此登记")
	if !ok {
		lines := make([]string, 0, len(pending))
		for _, e := range pending {
			lines = append(lines, migrationLine(e))
		}
		return fmt.Errorf("%s 缺少锚 %q，须手工登记（复制即用）:\n%s", path, "// NOTE: 新表在此登记", strings.Join(lines, "\n"))
	}

	// importfmt 落盘（校验拒写：语法破坏不落盘；import 三段归一）
	formatted, err := importfmt.Process(path, []byte(mounted))
	if err != nil {
		return fmt.Errorf("%s 登记后格式化失败（校验拒写，未落盘）: %w", path, err)
	}
	if err := os.WriteFile(path, formatted, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	fmt.Printf("已登记迁移: %s（%d 表）\n", path, len(pending))
	return nil
}

// uncommentModelImport 解开 model import 注释行（newmod 模板产物形态：
// // "server-api/modules/<m>/internal/model" // NOTE: 登记首个表后解开此 import）。
// 裸 import 已存在（非注释）时原样返回。
func uncommentModelImport(src, module string) string {
	modelPath := "server-api/modules/" + module + "/internal/model"
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") && strings.Contains(line, "\""+modelPath+"\"") {
			lines[i] = "\t" + "\"" + modelPath + "\""
			break
		}
	}
	return strings.Join(lines, "\n")
}

// containsRegisteredLine 非注释行含 mark 即已登记（注释行跳过）。
func containsRegisteredLine(src, mark string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(line, mark) {
			return true
		}
	}
	return false
}

// buildMigrationBlock 待登记条目的插入块（逐行）。
func buildMigrationBlock(pending []migrationEntry) string {
	lines := make([]string, 0, len(pending))
	for _, e := range pending {
		lines = append(lines, migrationLine(e))
	}
	return strings.Join(lines, "\n")
}

// migrationLine 单条登记行：表注释缺省时用 StructName 兜底。
func migrationLine(e migrationEntry) string {
	comment := e.TableComment
	if comment == "" {
		comment = e.StructName
	}
	return "\t&model." + e.StructName + "{}: \"" + comment + "\","
}
