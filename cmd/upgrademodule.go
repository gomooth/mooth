package cmd

import (
	"errors"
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

// upgradeModuleCmd 升级已装市场模块（受守护：不静默动本地修改——保留须显式
// --merge 逐文件三方合并，放弃须显式 --force，都不加则拒绝并给出路）。
var upgradeModuleCmd = &cobra.Command{
	Use:   "upgrade-module <name>",
	Short: "升级已装的市场成品模块",
	Long: `受守护的市场模块升级（装时基线对拍：无本地修改才自动执行；有本地修改
须 --merge / --force 显式表态，不静默动你的代码）：

  判脏（零网络，本地哈希对拍）→ 破坏性模型变更闸（旧有新无/字段类型或
  tag 变化即拒绝）→ 特征闸与三方依赖检测复跑 → 备份旧树 → remove+install
  原子串联 → 配置段用户值回放 →（--merge：把本地修改合并回新版）→ 编译
  自检；任一步失败恢复升级前状态（退出码 1）。

本地修改的出路（工具永不静默动你的修改）：
  --merge   逐文件三方合并，保留本地修改：以装时内容为基准，把你的修改合到
            新版上，已提交与未提交的修改同样处理。有冲突时冲突标记留在工作区，
            用你自己的 git 解决——此时模块已是新版，命令以退出码 2 结束（与
            模板升级的冲突退出码同口径）并列出这些文件；没有冲突标记但需要
            人工处理的情形（非文本文件、新版与你新增/删除的文件相抵等）同样
            以退出码 2 结束并逐个说明
  --force   显式放弃本地修改（已提交形态可事后 cherry-pick 捞回）
  revert    恢复装时形态后重跑升级

--merge 的基准（装时内容）有两个来源：先在项目的 git 历史里找与安装基线哈希相同的
版本，找不到时取安装基线记录的市场源里已装版本的同名文件。所以装完还没提交过原貌
也能用，带着本地修改连续使用 --merge 是支持的；两处都取不到时命令拒绝并列出这些
文件。

升级后：重启服务（AutoMigrate 幂等补列）→ 跑模块自举命令（如
rbac:sync-permissions）→ 建议提交一次获得新基线。

版本与基线：目标版本按「模块版本」指定（--version，如 0.5.0 / rbac/v0.5.0；
缺省升到该模块最新发布版，--version HEAD 取主干当前内容），判脏与合并都以
装时基线为基准。

示例:
  mooth upgrade-module rbac
  mooth upgrade-module rbac --version 0.5.0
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

		if err := upmod.Upgrade(upgradeModuleOptions(args[0])); err != nil {
			// 合并冲突不是「升级失败」：模块已是新版，冲突留给使用者解决。错误里
			// 带着需要人工处理的文件清单，原样打印；以退出码 2 结束（与模板升级
			// 同口径），其余失败 1
			if errors.Is(err, upmod.ErrMergeConflicts) {
				fmt.Printf("❌ %v\n", err)
			} else {
				fmt.Printf("❌ 模块升级失败: %v\n", err)
			}
			os.Exit(moduleUpgradeExitCode(err))
		}
	},
}

// upgradeModuleOptions 命令行参数到升级参数的装配。
func upgradeModuleOptions(name string) upmod.Options {
	return upmod.Options{
		Name:    name,
		Version: upgradeModuleVersion,
		Remote:  upgradeModuleRemote,
		Source:  upgradeModuleSource,
		Force:   upgradeModuleForce,
		Merge:   upgradeModuleMerge,
		DryRun:  upgradeModuleDryRun,
		Out:     os.Stdout,
		Verify:  verifyModuleUpgrade,
	}
}

func init() {
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleVersion, "version", "", "升级到的模块版本（0.5.0 / v0.5.0 / rbac/v0.5.0 三种写法等价；HEAD=主干当前内容；缺省=该模块最新发布版）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleForce, "force", false, "显式放弃本地修改（破坏性——已提交形态可 cherry-pick 捞回）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleMerge, "merge", false, "逐文件三方合并保留本地修改（冲突标记留在工作区；没有冲突标记的人工处理情形同样以退出码 2 结束；与 --force 互斥）")
	upgradeModuleCmd.Flags().BoolVar(&upgradeModuleDryRun, "dry-run", false, "预演：只输出变更摘要，不写入")
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleRemote, "remote", "", "市场仓远端地址（缺省=装时记录源，再缺省 github.com/gomooth/modules）")
	upgradeModuleCmd.Flags().StringVar(&upgradeModuleSource, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	rootCmd.AddCommand(upgradeModuleCmd)
}

// moduleUpgradeExitCode 模块升级命令的退出码：合并冲突 2（新版已落盘、冲突
// 待人工处理），其余失败 1（已恢复升级前状态）——与模板升级同口径，脚本可
// 据此分辨两种结局。
func moduleUpgradeExitCode(err error) int {
	if errors.Is(err, upmod.ErrMergeConflicts) {
		return 2
	}
	return 1
}
