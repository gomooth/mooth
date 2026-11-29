package genrepo

import (
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestImportGroupedModelFilter model.go / filter.go 的 import 必须 std/第三方两组
// 分隔（A1：模板侧保证形态——std 组在前、组间空行，即 goimports 分组口径；
// 现状 range Imports 单组混排 gorm.io/gorm+time 是 goimports -l 标红缺陷）。
func TestImportGroupedModelFilter(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := `
CREATE TABLE ` + "`users`" + ` (
  ` + "`id`" + ` bigint unsigned NOT NULL AUTO_INCREMENT,
  ` + "`nickname`" + ` varchar(64) NOT NULL DEFAULT '' COMMENT '昵称',
  ` + "`user_id`" + ` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',
  ` + "`expire_at`" + ` datetime DEFAULT NULL COMMENT '过期时间',
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`idx_nickname`" + ` (` + "`nickname`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户表';
`
	config := MultiDBGeneratorConfig{
		SQLContent:     sql,
		SelectedDB:     "platform",
		SelectedTables: []string{"users"},
		Module:         "order",
	}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("GenerateRepositoryMultiDB 失败: %v", err)
	}

	// groupOK 断言：std 组（time）在前、与第三方组（gorm.io/gorm）之间空行分隔。
	groupOK := func(t *testing.T, src []byte) {
		t.Helper()
		s := string(src)
		i := strings.Index(s, `"time"`)
		j := strings.Index(s, `"gorm.io/gorm"`)
		if i < 0 || j < 0 {
			t.Fatalf("import 应含 time 与 gorm.io/gorm:\n%s", s)
		}
		if i > j {
			t.Errorf("std 组（time）应在前、第三方（gorm.io/gorm）在后:\n%s", s)
		}
		if !regexp.MustCompile(`"time"\n\n\t"gorm\.io/gorm"`).MatchString(s) {
			t.Errorf("std 与第三方组之间应空行分隔（goimports 分组口径）:\n%s", s)
		}
	}

	model, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "model", "user.go"))
	if err != nil {
		t.Fatalf("model.go 缺失: %v", err)
	}
	groupOK(t, model)

	// struct 定义必须存在（终审 Critical 1 回归锚：模板重写曾丢 struct 段，
	// 五件套产物整体不可编译——dao 引用 model.User、migrate 登记 &model.User{}）
	modelSrc := string(model)
	if !strings.Contains(modelSrc, "type User struct") {
		t.Errorf("model.go 应含 type User struct（丢 struct = 产物不可编译）:\n%s", modelSrc)
	}
	// 字段断言用正则（gofmt 对 struct 字段做列对齐，空格数不稳定）
	for _, field := range []string{`Nickname\s+string`, `UserID\s+int64`, `ExpireAt\s+\*time\.Time`} {
		if !regexp.MustCompile(field).MatchString(modelSrc) {
			t.Errorf("model.go 应含字段 %s:\n%s", field, modelSrc)
		}
	}

	// filter 条件断言：产物含 import 块才适用（FilterFields 随表结构推导）
	filter, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "filter", "user.go"))
	if err != nil {
		t.Fatalf("filter.go 缺失: %v", err)
	}
	filterSrc := string(filter)
	if !strings.Contains(filterSrc, "type User struct") {
		t.Errorf("filter.go 应含 type User struct（丢 struct = 产物不可编译）:\n%s", filterSrc)
	}
	if strings.Contains(filterSrc, "import (") && strings.Contains(filterSrc, `"time"`) {
		groupOK(t, filter)
	}

	// 产物落盘即 gofmt 规范形态（防 genrepo 既有 formatGoFile 回归）
	for _, p := range [][]byte{model, filter} {
		formatted, err := format.Source(p)
		if err != nil {
			t.Fatalf("产物语法破坏: %v", err)
		}
		if string(formatted) != string(p) {
			t.Errorf("产物应为 gofmt 规范形态:\n%s", p)
		}
	}
}

// TestSplitImportsClassifier 分组判据直接单测（终审 Minor 1：首段无点判据对
// server-api 一类连字符段路径会误入 std 组——当前调用域固定四类不可达，钉死判据）。
func TestSplitImportsClassifier(t *testing.T) {
	std, third := splitImports([]string{
		"time", "context",
		"gorm.io/gorm", "github.com/shopspring/decimal",
		"server-api/internal/global",
	})

	if len(std) != 2 || std[0] != "context" || std[1] != "time" {
		t.Errorf("std 组应恰为 context+time（字母序）: %v", std)
	}
	wantThird := []string{"github.com/shopspring/decimal", "gorm.io/gorm", "server-api/internal/global"}
	if len(third) != len(wantThird) {
		t.Fatalf("third 组应 3 项（含 server-api 连字符路径不误入 std）: %v", third)
	}
	for i, w := range wantThird {
		if third[i] != w {
			t.Errorf("third[%d] 应为 %s，实为 %s", i, w, third[i])
		}
	}
}
