package cmd

import (
	"testing"

	"github.com/spf13/cobra"
)

// initCmdOf 从根命令树取 init 命令。
func initCmdOf(t *testing.T) *cobra.Command {
	t.Helper()
	for _, c := range rootCmd.Commands() {
		if c.Name() == "init" {
			return c
		}
	}
	return nil
}

// TestInitCmdRegistered 命令注册与旗标接线。
func TestInitCmdRegistered(t *testing.T) {
	cmd := initCmdOf(t)
	if cmd == nil {
		t.Fatal("init 命令未注册")
	}
	for _, flag := range []string{"source", "tag", "branch"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("缺旗标 --%s", flag)
		}
	}
}

// TestInitArgs 可选单参（两形态：缺参=当前目录、给名=指定目录）。
func TestInitArgs(t *testing.T) {
	cmd := initCmdOf(t)
	if cmd == nil {
		t.Fatal("命令未注册")
	}
	if cmd.Args == nil {
		t.Fatal("应声明 Args（可选单参形态）")
	}
	// MaximumNArgs(1)：零参与单参都过，双参报错
	if err := cmd.Args(cmd, nil); err != nil {
		t.Fatalf("零参应放行（当前目录形态）: %v", err)
	}
	if err := cmd.Args(cmd, []string{"app"}); err != nil {
		t.Fatalf("单参应放行（指定目录形态）: %v", err)
	}
	if err := cmd.Args(cmd, []string{"a", "b"}); err == nil {
		t.Fatal("双参应报错")
	}
}
