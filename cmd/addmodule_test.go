package cmd

import (
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/spf13/cobra"
)

// TestAddModuleSourceLabel 源展示行四组取值：远端缺省走默认市场仓，版本缺省 @latest。
func TestAddModuleSourceLabel(t *testing.T) {
	for _, tc := range []struct {
		remote, version, want string
	}{
		{"", "", "默认市场仓 @latest"},
		{"", "0.2.0", "默认市场仓 @0.2.0"},
		{"https://x", "", "https://x @latest"},
		{"https://x", "0.2.0", "https://x @0.2.0"},
	} {
		if got := addModuleSourceLabel(tc.remote, tc.version); got != tc.want {
			t.Errorf("addModuleSourceLabel(%q, %q) = %q, 期望 %q", tc.remote, tc.version, got, tc.want)
		}
	}
}

// TestInstalledLabel 装后标签三形态：本地源、未发布内容（head）、发布版。
func TestInstalledLabel(t *testing.T) {
	if got := installedLabel(nil, "rbac"); got != "本地源当前内容" {
		t.Errorf("nil 基线应标「本地源当前内容」，得到 %q", got)
	}
	local := &addmod.Baseline{Version: "local:/tmp/market", Ref: "abc123", Format: addmod.BaselineSnapshotFormat}
	if got := installedLabel(local, "rbac"); got != "本地源当前内容" {
		t.Errorf("local: 形态应标「本地源当前内容」，得到 %q", got)
	}
	head := &addmod.Baseline{Version: "0.2.0", Ref: "def456", Format: addmod.BaselineSnapshotFormat}
	if !modver.IsHead(modver.Installed{Name: "rbac", Version: head.Version, Ref: head.Ref, Format: head.Format}) {
		t.Fatalf("测试夹具应是 head 形态")
	}
	if got := installedLabel(head, "rbac"); got != "0.2.0+head（未发布内容）" {
		t.Errorf("未发布内容应标「0.2.0+head（未发布内容）」，得到 %q", got)
	}
	tagged := &addmod.Baseline{Version: "0.2.0", Ref: modver.Tag("rbac", "0.2.0"), Format: addmod.BaselineSnapshotFormat}
	if got := installedLabel(tagged, "rbac"); got != "0.2.0" {
		t.Errorf("发布版应标「0.2.0」，得到 %q", got)
	}
}

// addModuleCmdOf 取 add-module 命令。
func addModuleCmdOf(t *testing.T) *cobra.Command {
	t.Helper()
	for _, c := range rootCmd.Commands() {
		if c.Name() == "add-module" {
			return c
		}
	}
	t.Fatal("add-module 命令未注册")
	return nil
}

// TestAddModuleFlagsDescribeModuleVersion --version 旗标说明按「模块版本」
// 新语义描述，并说明 HEAD 取主干当前内容、缺省装最新发布版。
func TestAddModuleFlagsDescribeModuleVersion(t *testing.T) {
	flag := addModuleCmdOf(t).Flags().Lookup("version")
	if flag == nil {
		t.Fatal("缺旗标 --version")
	}
	for _, want := range []string{"模块版本", "HEAD"} {
		if !strings.Contains(flag.Usage, want) {
			t.Errorf("--version 旗标说明应含 %q: %s", want, flag.Usage)
		}
	}
	if strings.Contains(flag.Usage, "远端 tag 取版") {
		t.Errorf("--version 旗标说明不应再说「远端 tag 取版」: %s", flag.Usage)
	}
}

// TestAddModuleDryRunFlag --dry-run 旗标存在且为布尔形，说明与
// upgrade-module 同口径（预演只输出变更摘要，不写入）。
func TestAddModuleDryRunFlag(t *testing.T) {
	flag := addModuleCmdOf(t).Flags().Lookup("dry-run")
	if flag == nil {
		t.Fatal("缺旗标 --dry-run")
	}
	if flag.Value.Type() != "bool" {
		t.Errorf("--dry-run 应为布尔旗标，得到 %s", flag.Value.Type())
	}
	if flag.Usage != "预演：只输出变更摘要，不写入" {
		t.Errorf("--dry-run 旗标说明应与 upgrade-module 同口径: %s", flag.Usage)
	}
}
