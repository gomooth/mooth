package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// upgradeModuleCmdOf 取 upgrade-module 命令。
func upgradeModuleCmdOf(t *testing.T) *cobra.Command {
	t.Helper()
	for _, c := range rootCmd.Commands() {
		if c.Name() == "upgrade-module" {
			return c
		}
	}
	t.Fatal("upgrade-module 命令未注册")
	return nil
}

// TestUpgradeModuleHelpDescribesMerge 命令说明与 --merge 旗标说明按现行行为描述：
// 逐文件三方合并保留本地修改，有冲突时命令以退出码 2 结束；不再有 stash 的说法。
// 合并的基准（装时内容）有两个来源——项目的 git 历史、市场源的已装版本——带着本地
// 修改连续使用 --merge 是支持的，说明里不再把提交当成找到基准的前提。
func TestUpgradeModuleHelpDescribesMerge(t *testing.T) {
	cmd := upgradeModuleCmdOf(t)
	flag := cmd.Flags().Lookup("merge")
	if flag == nil {
		t.Fatal("缺旗标 --merge")
	}
	for name, text := range map[string]string{"命令说明": cmd.Long, "旗标说明": flag.Usage} {
		if strings.Contains(text, "stash") {
			t.Errorf("%s不应再提 stash（合并不经过 stash）:\n%s", name, text)
		}
		if !strings.Contains(text, "三方合并") {
			t.Errorf("%s应说明 --merge 是三方合并:\n%s", name, text)
		}
	}
	if !strings.Contains(cmd.Long, "退出码 2") {
		t.Errorf("命令说明应写明有冲突时以退出码 2 结束:\n%s", cmd.Long)
	}

	base := helpParagraph(cmd.Long, "--merge 的基准")
	if base == "" {
		t.Fatalf("命令说明应有讲 --merge 基准来源的一段:\n%s", cmd.Long)
	}
	for _, want := range []string{"git 历史", "市场源", "连续"} {
		if !strings.Contains(base, want) {
			t.Errorf("说明 --merge 基准的一段应提到 %q（装时内容先取项目 git 历史、取不到时取市场源的已装版本，可连续使用）:\n%s", want, base)
		}
	}
	for _, stale := range []string{"先提交一次", "才找得到"} {
		if strings.Contains(base, stale) {
			t.Errorf("说明 --merge 基准的一段不应再把提交当成找到基准的前提（%q）:\n%s", stale, base)
		}
	}
}

// TestUpgradeModuleHelpDescribesModuleVersion upgrade-module 帮助文案按「模块
// 版本」新语义描述：不再说「远端 tag 取版」，--version 旗标说明含「模块版本」
// 与「HEAD」。
func TestUpgradeModuleHelpDescribesModuleVersion(t *testing.T) {
	cmd := upgradeModuleCmdOf(t)
	if strings.Contains(cmd.Long, "远端 tag 取版") {
		t.Errorf("命令说明不应再说「远端 tag 取版」:\n%s", cmd.Long)
	}
	if strings.Contains(cmd.Long, "缺省=市场源默认分支 HEAD") {
		t.Errorf("命令说明不应再说「缺省=市场源默认分支 HEAD」（实际缺省升最新发布版）:\n%s", cmd.Long)
	}
	if !strings.Contains(cmd.Long, "缺省升到该模块最新发布版") {
		t.Errorf("命令说明应写明缺省升到最新发布版:\n%s", cmd.Long)
	}
	if !strings.Contains(cmd.Long, "--version HEAD") {
		t.Errorf("命令说明应写明 HEAD 取主干当前内容:\n%s", cmd.Long)
	}
	if strings.Contains(cmd.Long, "--version v0.5.0") {
		t.Errorf("示例应用不带 v 前缀的版本写法（--version 0.5.0）:\n%s", cmd.Long)
	}
	if !strings.Contains(cmd.Long, "模块版本") {
		t.Errorf("命令说明应按「模块版本」语义描述:\n%s", cmd.Long)
	}
	flag := cmd.Flags().Lookup("version")
	if flag == nil {
		t.Fatal("缺旗标 --version")
	}
	for _, want := range []string{"模块版本", "HEAD"} {
		if !strings.Contains(flag.Usage, want) {
			t.Errorf("--version 旗标说明应含 %q: %s", want, flag.Usage)
		}
	}
}

// helpParagraph 说明文本里以 marker 开头的那一段（到下一个空行为止）；没有这一段
// 返回空串。
func helpParagraph(long, marker string) string {
	_, rest, ok := strings.Cut(long, marker)
	if !ok {
		return ""
	}
	paragraph, _, _ := strings.Cut(rest, "\n\n")
	return marker + paragraph
}

// TestUpgradeModuleVerifyErrorDropsRetainedNote 模块升级的编译自检失败后，升级会
// 恢复升级前状态——报错里不能留着生成命令那句「产物已保留未回滚」（两句互相
// 矛盾）。失败的步骤与编译输出照旧保留；自检通过时原样放行。
func TestUpgradeModuleVerifyErrorDropsRetainedNote(t *testing.T) {
	verify := upgradeModuleOptions("rbac").Verify
	if verify == nil {
		t.Fatal("升级命令应装配编译自检")
	}

	t.Run("编译失败", func(t *testing.T) {
		t.Chdir(filepath.Join("..", "internal", "preflight", "testdata", "broken"))
		err := verify()
		if err == nil {
			t.Fatal("自检失败应返回错误")
		}
		msg := err.Error()
		if strings.Contains(msg, "产物已保留未回滚") {
			t.Fatalf("升级的编译自检失败后会恢复升级前状态，报错不应再说产物保留: %s", msg)
		}
		for _, want := range []string{"go build ./...", "undefinedSymbol", "模块升级"} {
			if !strings.Contains(msg, want) {
				t.Errorf("报错应保留 %q: %s", want, msg)
			}
		}
	})
	t.Run("自检通过", func(t *testing.T) {
		t.Chdir(filepath.Join("..", "internal", "preflight", "testdata", "mini"))
		if err := verify(); err != nil {
			t.Fatalf("自检通过不应报错: %v", err)
		}
	})
}
