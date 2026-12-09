package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/term"
)

// TestGuardInteractiveBlocked 非交互环境（stdin 非 TTY 或 --no-interactive）
// 必须报错且不进 huh——挂死 AI 与非交互脚本是设计红线。报错文案含缺失
// 参数描述与完整可粘贴命令示例（可粘贴内容必须有测试锁定）。
func TestGuardInteractiveBlocked(t *testing.T) {
	t.Cleanup(func() { noInteractive = false })

	guard := func() error {
		return guardInteractive("模块名、--faces", "mooth new-module order --faces user,admin")
	}

	// 非 TTY（CI/管道天然成立）：报错含 missing 与 example 全串
	if !term.IsTerminal(os.Stdin.Fd()) {
		err := guard()
		if err == nil {
			t.Fatal("非 TTY 环境应报错（防 huh 挂死）")
		}
		for _, want := range []string{"非交互", "模块名、--faces", "mooth new-module order --faces user,admin"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("报错应含 %q，实际: %v", want, err)
			}
		}
	} else {
		// TTY 下旗标强制非交互：即使终端也报错（AI 脚本确定性）
		noInteractive = true
		if err := guard(); err == nil {
			t.Fatal("--no-interactive 强制下即使 TTY 也应报错")
		}
	}

	// 旗标路径双环境都验（TTY 分支上面已验；此处确保旗标优先生效）
	noInteractive = true
	if err := guard(); err == nil {
		t.Fatal("旗标命中应报错")
	}
}

// TestGuardInteractiveAllowsTTY TTY 且未设旗标 → 放行进 huh（交互体验保留给
// 真人）。测试进程为 TTY 时才断言此分支（环境自适应——诚实于运行环境，
// TTY happy 路径的完整验证归 Task 8/9 终验人工覆盖）。
func TestGuardInteractiveAllowsTTY(t *testing.T) {
	t.Cleanup(func() { noInteractive = false })
	if !term.IsTerminal(os.Stdin.Fd()) {
		t.Skip("测试进程 stdin 非 TTY，TTY 放行分支归终验人工覆盖")
	}
	if err := guardInteractive("x", "mooth demo"); err != nil {
		t.Errorf("TTY 且无旗标应放行，实际: %v", err)
	}
}

// TestCmdExamples 各命令示例串结构：每条含 "mooth <命令名> " 前缀且带显式
// 参数（可粘贴即正确——缺参报错给的示例若错，用户照抄必挂）。
func TestCmdExamples(t *testing.T) {
	for name, example := range cmdExamples {
		if !strings.HasPrefix(example, "mooth "+name+" ") {
			t.Errorf("%s 示例应含 \"mooth %s \" 前缀，实际: %q", name, name, example)
		}
		if len(strings.Fields(example)) < 3 {
			t.Errorf("%s 示例应带显式参数（可粘贴完整命令），实际: %q", name, example)
		}
	}
	// 代表性精确断言：与 Long 文档示例行逐字一致
	if got := cmdExamples["new-module"]; got != "mooth new-module order --faces user,admin" {
		t.Errorf("new-module 示例与 Long 文档漂移: %q", got)
	}
	if got := cmdExamples["add-consumer"]; got != "mooth add-consumer demo --topic demo.events" {
		t.Errorf("add-consumer 示例与 Long 文档漂移: %q", got)
	}
}

// TestCmdExamplesHasAddModule add-module 的示例命令完整可粘贴：命令层在非交互
// 缺参的报错里引用它，表里没有这个键时取到空串，报错末尾就是一个空示例。
func TestCmdExamplesHasAddModule(t *testing.T) {
	got := cmdExamples["add-module"]
	if !strings.HasPrefix(got, "mooth add-module ") {
		t.Fatalf("add-module 示例应以 \"mooth add-module \" 开头，实际: %q", got)
	}
	if want := "mooth add-module rbac --source /path/to/modules-clone"; got != want {
		t.Errorf("add-module 示例应与 Long 文档示例行逐字一致，期望 %q，实际 %q", want, got)
	}
}

// TestCmdExamplesCoverGuardedCommands 命令层引用的每个示例键都在表里：
// TestCmdExamples 按已有的键遍历，看不到「引用了却不存在的键」，这里从命令
// 源码反查。
func TestCmdExamplesCoverGuardedCommands(t *testing.T) {
	ref := regexp.MustCompile(`cmdExamples\["([^"]+)"\]`)
	files, err := filepath.Glob(filepath.Join(".", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range ref.FindAllStringSubmatch(string(src), -1) {
			seen++
			if cmdExamples[key[1]] == "" {
				t.Errorf("%s 引用的示例 %q 不在 cmdExamples 表里（非交互缺参的报错会给出空示例）", filepath.Base(file), key[1])
			}
		}
	}
	if seen == 0 {
		t.Fatal("没有扫到任何 cmdExamples 引用，扫描失效")
	}
}
