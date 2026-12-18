package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
)

// TestRootHasAddMigration add-migration 命令注册与旗标接线（五个旗标一个不少）。
func TestRootHasAddMigration(t *testing.T) {
	var cmd *cobra.Command
	for _, c := range rootCmd.Commands() {
		if c.Name() == "add-migration" {
			cmd = c
			break
		}
	}
	if cmd == nil {
		t.Fatal("add-migration 命令未注册")
	}
	for _, flag := range []string{"name", "model", "comment", "checksum", "allow-template-module"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("缺旗标 --%s", flag)
		}
	}
}

// TestAddMigrationExampleRegistered 示例串与 Long 文档示例行逐字一致：非交互
// 缺参报错引用它，用户照抄必须可粘贴即正确。
func TestAddMigrationExampleRegistered(t *testing.T) {
	if got := cmdExamples["add-migration"]; got != "mooth add-migration demo --name add_status_index" {
		t.Errorf("add-migration 示例漂移，期望 %q，实际 %q", "mooth add-migration demo --name add_status_index", got)
	}
}

// TestAddMigrationInteractiveGuard 非交互缺参守卫：报错含缺失参数描述与完整
// 命令示例（防 huh 挂死 AI 与脚本，同 interactive_test.go 的设计红线）。
func TestAddMigrationInteractiveGuard(t *testing.T) {
	t.Cleanup(func() { noInteractive = false })

	guard := func() error {
		return guardInteractive("模块名、--name", cmdExamples["add-migration"])
	}

	// 非 TTY（CI/管道天然成立）：报错含 missing 与 example 全串
	if !term.IsTerminal(os.Stdin.Fd()) {
		err := guard()
		if err == nil {
			t.Fatal("非 TTY 环境应报错（防 huh 挂死）")
		}
		for _, want := range []string{"非交互", "模块名、--name", "mooth add-migration demo --name add_status_index"} {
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

	// 旗标路径双环境都验（确保旗标优先生效）
	noInteractive = true
	if err := guard(); err == nil {
		t.Fatal("旗标命中应报错")
	}
}
