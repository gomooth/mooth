package cmd

import (
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/upmod"
	"github.com/spf13/cobra"
)

var (
	upgradeModuleVersion string
	upgradeModuleForce   bool
	upgradeModuleMerge   bool
	upgradeModuleDryRun  bool
	upgradeModuleRemote  string
	upgradeModuleSource  string
)

// upgradeModuleCmd 升级已装市场模块（受守护：树干净才动，有本地修改
// 拒绝并给出路——放弃须显式 --force）。
var upgradeModuleCmd = &cobra.Command{
	Use:   "upgrade-module <name>",
	Short: "升级已装的市场成品模块",
	Long: `受守护的市场模块升级（装时基线对拍，树干净才执行）：

  判脏（零网络，本地哈希对拍）→ 破坏性模型变更闸（旧有新无/字段类型或
  tag 变化即拒绝）→ 特征闸与三方依赖检测复跑 → 备份旧树 → remove+install
  原子串联 → 配置段用户值回放 → 编译自检；任一步失败恢复升级前状态。

本地修改的出路（工具永不静默动你的修改）：
  --merge   git stash 桥接（stash → 干净升级 → pop 三方合并；
            冲突标记留工作区，用你自己的 git 解决）
  --force   显式放弃本地修改（已提交形态可事后 cherry-pick 捞回）
  revert    恢复装时形态后重跑升级

升级后：重启服务（AutoMigrate 幂等补列）→ 跑模块自举命令（如
rbac:sync-permissions）→ 建议提交一次获得新基线。

示例:
  mooth upgrade-module rbac
  mooth upgrade-module rbac --version v0.5.0
  mooth upgrade-module rbac --dry-run`,
	Args: cobra.ExactArgs(1), // 破坏性命令族：参数显式，不进交互模式
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		if err := upmod.Upgrade(upmod.Options{
			Name:    args[0],
			Version: upgradeModuleVersion,
			Remote:  upgradeModuleRemote,
			Source:  upgradeModuleSource,
			Force:   upgradeModuleForce,
			Merge:   upgradeModuleMerge,
			DryRun:  upgradeModuleDryRun,
			Out:     os.Stdout,
			Verify:  finishBuild,
		}); err != nil {
			fmt.Printf("❌ 模块升级失败: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleVersion, "version", "", "远端 tag 取版（如 v0.5.0；缺省=默认分支 HEAD）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleForce, "force", false, "显式放弃本地修改（破坏性——已提交形态可 cherry-pick 捞回）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleMerge, "merge", false, "git stash 桥接保留本地修改（冲突用你自己的 git 解决）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleDryRun, "dry-run", false, "预演：只输出变更摘要，不写入")
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleRemote, "remote", "", "市场仓远端地址（缺省=装时记录源，再缺省 github.com/gomooth/modules）")
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleSource, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	rootCmd.AddCommand(upgradeModuleCmd)
}
