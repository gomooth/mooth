package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/tmplup"
	"github.com/gomooth/mooth/internal/upmod"
	"github.com/spf13/cobra"
)

// TestUpgradeTemplateCmdRegistered 命令注册与旗标接线。
func TestUpgradeTemplateCmdRegistered(t *testing.T) {
	var cmd *cobra.Command
	for _, c := range rootCmd.Commands() {
		if c.Name() == "upgrade-template" {
			cmd = c
			break
		}
	}
	if cmd == nil {
		t.Fatal("upgrade-template 命令未注册")
	}
	for _, flag := range []string{"source", "tag", "branch", "receive-module", "dry-run", "force", "merge", "allow-downgrade"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("缺旗标 --%s", flag)
		}
	}
}

// TestUpgradeTemplateHelpMentionsAllowDowngrade 帮助文本写明 --allow-downgrade
// 的用途：目标版本低于已装基线时缺省拒绝升级，该旗标才放行。
func TestUpgradeTemplateHelpMentionsAllowDowngrade(t *testing.T) {
	var cmd *cobra.Command
	for _, c := range rootCmd.Commands() {
		if c.Name() == "upgrade-template" {
			cmd = c
			break
		}
	}
	if cmd == nil {
		t.Fatal("upgrade-template 命令未注册")
	}
	flag := cmd.Flags().Lookup("allow-downgrade")
	if flag == nil {
		t.Fatal("缺旗标 --allow-downgrade")
	}
	// 命令说明写出这道闸与出路旗标；旗标说明（help 里跟在旗标名之后）写明用途
	if !strings.Contains(cmd.Long, "低于已装基线") || !strings.Contains(cmd.Long, "--allow-downgrade") {
		t.Errorf("命令说明应写明目标低于已装基线时拒绝升级与 --allow-downgrade 出路，实际:\n%s", cmd.Long)
	}
	if !strings.Contains(flag.Usage, "低于已装基线") {
		t.Errorf("旗标说明应写明用途（目标版本低于已装基线时放行），实际:\n%s", flag.Usage)
	}
}

// TestUpgradeTemplateNoArgs 非参数破坏性命令（Args 校验零参）。
func TestUpgradeTemplateNoArgs(t *testing.T) {
	var cmd *cobra.Command
	for _, c := range rootCmd.Commands() {
		if c.Name() == "upgrade-template" {
			cmd = c
			break
		}
	}
	if cmd == nil {
		t.Fatal("命令未注册")
	}
	if cmd.Args == nil {
		t.Fatal("应声明 Args（破坏性命令族参数显式）")
	}
}

// writeGoModule 在 dir 建最小 Go 模块：go.mod 加 files（相对路径 → 源码）。
func writeGoModule(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	all := map[string]string{"go.mod": "module probe\n\ngo 1.27\n"}
	for rel, src := range files {
		all[rel] = src
	}
	for rel, src := range all {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestUpgradeVerifyErrorDropsRetainedNote 模板升级的编译自检失败后，升级会
// 撤回已写入的变更——报错里不能留着生成命令那句「产物已保留未回滚」（两句
// 互相矛盾）。编译失败与静态检查失败两种报错的通用结尾都换成升级的说法，
// 失败的步骤与编译输出照旧保留；自检通过时原样放行。
func TestUpgradeVerifyErrorDropsRetainedNote(t *testing.T) {
	check := func(t *testing.T, err error, step, output string) {
		t.Helper()
		if err == nil {
			t.Fatal("自检失败应返回错误")
		}
		msg := err.Error()
		if strings.Contains(msg, "产物已保留未回滚") {
			t.Fatalf("升级的编译自检失败后变更会撤回，报错不应再说产物保留: %s", msg)
		}
		for _, want := range []string{step, output, "模板升级"} {
			if !strings.Contains(msg, want) {
				t.Errorf("报错应保留 %q: %s", want, msg)
			}
		}
	}

	t.Run("编译失败", func(t *testing.T) {
		t.Chdir(filepath.Join("..", "internal", "preflight", "testdata", "broken"))
		check(t, verifyAfterUpgrade(), "go build ./...", "undefinedSymbol")
	})
	t.Run("静态检查失败", func(t *testing.T) {
		// 编译能过，测试文件引用了不存在的符号——只有静态检查会编译测试文件
		dir := t.TempDir()
		writeGoModule(t, dir, map[string]string{
			"main.go":      "package main\n\nfunc main() {}\n",
			"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestProbe(t *testing.T) {\n\tundefinedInTest()\n}\n",
		})
		t.Chdir(dir)
		check(t, verifyAfterUpgrade(), "go vet ./...", "undefinedInTest")
	})
	t.Run("自检通过", func(t *testing.T) {
		t.Chdir(filepath.Join("..", "internal", "preflight", "testdata", "mini"))
		if err := verifyAfterUpgrade(); err != nil {
			t.Fatalf("自检通过不应报错: %v", err)
		}
	})
}

// TestUpgradeExitCode 升级命令的退出码契约：合并冲突 2（结果已落盘待人工
// 处理，错误链包裹同样识别），其余失败 1（已恢复升级前状态）。脚本据此
// 分辨「已落盘待处理」与「已回滚」两种结局。
func TestUpgradeExitCode(t *testing.T) {
	if got := upgradeExitCode(tmplup.ErrMergeConflicts); got != 2 {
		t.Errorf("合并冲突退出码应为 2，实际 %d", got)
	}
	wrapped := fmt.Errorf("升级链: %w", tmplup.ErrMergeConflicts)
	if got := upgradeExitCode(wrapped); got != 2 {
		t.Errorf("错误链包裹的合并冲突退出码应为 2，实际 %d", got)
	}
	if got := upgradeExitCode(errors.New("boom")); got != 1 {
		t.Errorf("其余失败退出码应为 1，实际 %d", got)
	}
	// 模块升级同口径：冲突 2、其余 1（脚本据此分辨两种结局，两条命令一致）
	if got := moduleUpgradeExitCode(upmod.ErrMergeConflicts); got != 2 {
		t.Errorf("模块升级合并冲突退出码应为 2，实际 %d", got)
	}
	if got := moduleUpgradeExitCode(errors.New("boom")); got != 1 {
		t.Errorf("模块升级其余失败退出码应为 1，实际 %d", got)
	}
}
