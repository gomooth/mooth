package importfmt

import (
	"reflect"
	"strings"
	"testing"

	"golang.org/x/tools/imports"
)

// processPlain 闸口径幂等处理：goimports CLI `goimports -l -local server-api`
// 同源（x/tools imports.Process + LocalPrefix 全局变量 + nil Options）。
func processPlain(t *testing.T, src string) (string, error) {
	t.Helper()
	imports.LocalPrefix = LocalPrefix
	out, err := imports.Process("gate.go", []byte(src), nil)
	return string(out), err
}

// TestFormat_RawStringImportBlockUntouched 裸字符串内的 import 块文本不是
// import 声明：文件自身无（或不同于该位置的）import 块时，字符串内容必须
// 逐字保留——行扫描会把字符串里顶格的 `import (` 当真块按三桶重排（终审
// Important #1）；块定位必须经 go/parser 的 ImportDecl 判定。
func TestFormat_RawStringImportBlockUntouched(t *testing.T) {
	inner := "import (\n\t\"fmt\"\n\n\t\"server-api/internal/x\"\n\t\"github.com/gomooth/y\"\n)\n"
	// backtick 后换行，字符串内容里出现顶格 `import (` —— 行扫描的误命中形态
	src := "package p\n\nvar fixture = `\n" + inner + "`\n"
	out, err := Format("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, inner) {
		t.Errorf("裸字符串内的 import 块文本被改写（应逐字保留）:\n%s", s)
	}
}

// TestFormat_AllCommentImportBlock 内核行为锁定（pinning）：全注释 import
// 块（无真实条目）经 Format 整块剥除、注释上提为后续声明 doc——x/tools
// 内核行为非本包逻辑，锁定以防升级时静默漂移；真实模板恒有真实条目，
// 此形态输入近乎非法（Format doc 已声明该边角）。
func TestFormat_AllCommentImportBlock(t *testing.T) {
	src := "package p\n\nimport (\n\t// \"server-api/internal/x\"\n\t// \"github.com/gomooth/y\"\n)\n\nvar _ = 1\n"
	out, err := Format("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	s := string(out)
	if strings.Contains(s, "import (") {
		t.Errorf("全注释 import 块应被内核剥除（行为漂移，核对 x/tools 升级）:\n%s", s)
	}
	if !strings.Contains(s, "// \"server-api/internal/x\"") {
		t.Errorf("注释文本应上提保留:\n%s", s)
	}
}

// parseImportGroups 提取源码首个 import ( ... ) 块并按空行切段（段内为逐行
// trim 后的条目串）。
func parseImportGroups(t *testing.T, src string) [][]string {
	t.Helper()
	start := strings.Index(src, "import (")
	if start < 0 {
		t.Fatalf("输出缺 import 块:\n%s", src)
	}
	endRel := strings.Index(src[start:], "\n)")
	body := src[start+len("import (") : start+endRel]
	var groups [][]string
	var cur []string
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, trimmed)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

func TestProcess_MixedSingleGroup(t *testing.T) {
	src := "package p\n\nimport (\n\t\"fmt\"\n\t\"server-api/internal/global\"\n\t\"gorm.io/gorm\"\n)\n\nvar _ = fmt.Println\nvar _ = global.G\nvar _ = gorm.G\n"
	out, err := Process("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	groups := parseImportGroups(t, string(out))
	want := [][]string{
		{`"fmt"`},
		{`"gorm.io/gorm"`},
		{`"server-api/internal/global"`},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("段形态 = %v, want %v（std/三方/本项目三段）\n输出:\n%s", groups, want, out)
	}
}

func TestProcess_AliasPreserved(t *testing.T) {
	src := "package p\n\nimport (\n\tfwmod \"github.com/gomooth/framework/module\"\n\tsvc \"server-api/modules/x\"\n)\n\nvar _ = fwmod.M\nvar _ = svc.S\n"
	out, err := Process("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	groups := parseImportGroups(t, string(out))
	want := [][]string{
		{`fwmod "github.com/gomooth/framework/module"`},
		{`svc "server-api/modules/x"`},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("别名段形态 = %v, want %v（别名前缀保留、三方段在前本项目段在后）\n输出:\n%s", groups, want, out)
	}
}

func TestProcess_ImportLineCommentsPreserved(t *testing.T) {
	src := "package p\n\nimport (\n\t\"fmt\" // 标准库行注释\n)\n\n// 块外声明注释\nvar _ = fmt.Println\n"
	out, err := Process("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "// 标准库行注释") {
		t.Errorf("import 行注释被剥（Options.Comments 须显式 true）:\n%s", s)
	}
	if !strings.Contains(s, "// 块外声明注释") {
		t.Errorf("块外注释被剥:\n%s", s)
	}
}

// TestFormat_ResegmentsToThreeGroups 段序强制：纯净多段（模板渲染的典型
// 形态——五段 L/T 交替）必须重排为固定三段 std/三方/本项目，段内字母序。
// x/tools 内核只段纯净化不强排段序，三段重建是本包的自有职责。
func TestFormat_ResegmentsToThreeGroups(t *testing.T) {
	src := "package p\n\nimport (\n\t\"context\"\n\t\"log/slog\"\n\n\t\"server-api/internal/registry\"\n\t\"server-api/modules/demo/internal/core\"\n\n\t\"server-api/internal/mqhelper\"\n\t\"server-api/modules/demo/consumer\"\n\n\tfwmod \"github.com/gomooth/framework/module\"\n)\n\nvar _ = context.Background\nvar _ = slog.Info\nvar _ = registry.R\nvar _ = core.C\nvar _ = mqhelper.M\nvar _ = consumer.C\nvar _ = fwmod.F\n"
	out, err := Format("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	groups := parseImportGroups(t, string(out))
	want := [][]string{
		{`"context"`, `"log/slog"`},
		{`fwmod "github.com/gomooth/framework/module"`},
		{`"server-api/internal/mqhelper"`, `"server-api/internal/registry"`, `"server-api/modules/demo/consumer"`, `"server-api/modules/demo/internal/core"`},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("段形态 = %v, want %v（固定三段 std/三方/本项目，段内字母序）\n%s", groups, want, out)
	}
}

// TestFormat_CommentLineAsGroupDoc import 块内的注释行（如 migrate 模板的
// 「// "server-api/..." // NOTE: 登记首个表后解开此 import」）按 goimports
// 内核语义重建为**后续条目的 doc**：注释与条目同段（group）、该 group 与前
// 一段空行分隔——段中裸跟形态过不了 make fmt/pre-commit 闸（内核要求 group
// 分隔）。group 随条目 path 参与桶内排序，不得丢行。
func TestFormat_CommentLineAsGroupDoc(t *testing.T) {
	src := "package p\n\nimport (\n\t\"context\"\n\n\t\"server-api/internal/dao\"\n\t// \"server-api/modules/demo/internal/model\" // NOTE: 登记首个表后解开此 import\n\t\"server-api/internal/registry\"\n\n\t\"github.com/gomooth/xerror\"\n)\n\nvar _ = context.Background\nvar _ = dao.D\nvar _ = registry.R\nvar _ = xerror.X\n"
	out, err := Format("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "// \"server-api/modules/demo/internal/model\" // NOTE: 登记首个表后解开此 import") {
		t.Errorf("注释行丢失:\n%s", s)
	}
	groups := parseImportGroups(t, s)
	want := [][]string{
		{`"context"`},
		{`"github.com/gomooth/xerror"`},
		{`"server-api/internal/dao"`},
		{`// "server-api/modules/demo/internal/model" // NOTE: 登记首个表后解开此 import`, `"server-api/internal/registry"`},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("段形态 = %v, want %v（注释归属后续条目 registry=doc group，dao 更小独立段在前）\n%s", groups, want, out)
	}
	// 核心断言：产物经 x/tools 内核（goimports CLI 同源）幂等——闸口径
	plain, err := processPlain(t, s)
	if err != nil {
		t.Fatalf("plain 处理失败: %v", err)
	}
	if plain != s {
		t.Errorf("产物非 goimports 幂等（过不了闸）:\n--- 幂等期待 ---\n%s\n--- 产物 ---\n%s", plain, s)
	}
}

// TestFormat_UnusedImportsPreserved 渲染骨架场景：模板预留 import（后续
// 追加的函数才使用——如 producer.go 基座）必须保留，同时三段归一生效。
// Format 与 Process 的分野即在此：Format 只归一不增删。
func TestFormat_UnusedImportsPreserved(t *testing.T) {
	src := "package p\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\t\"server-api/internal/mqhelper\"\n\t\"github.com/gomooth/xerror\"\n)\n\nvar _ = fmt.Println\n"
	out, err := Format("p.go", []byte(src))
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	s := string(out)
	for _, want := range []string{`"context"`, `"server-api/internal/mqhelper"`, `"github.com/gomooth/xerror"`} {
		if !strings.Contains(s, want) {
			t.Errorf("预留 import %s 被删（Format 不得增删）:\n%s", want, s)
		}
	}
	groups := parseImportGroups(t, s)
	want := [][]string{
		{`"context"`, `"fmt"`},
		{`"github.com/gomooth/xerror"`},
		{`"server-api/internal/mqhelper"`},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("段形态 = %v, want %v（未用 import 仍在时三段归一照常）\n%s", groups, want, s)
	}
}
