package cmd

import (
	"testing"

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
	for _, flag := range []string{"source", "tag", "branch", "receive-module", "dry-run", "force", "merge"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("缺旗标 --%s", flag)
		}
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
