package cmd

import (
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/tmplup"
	"github.com/spf13/cobra"
)

var (
	upgradeTemplateSource        string
	upgradeTemplateTag           string
	upgradeTemplateBranch        string
	upgradeTemplateReceiveModule []string
	upgradeTemplateDryRun        bool
	upgradeTemplateForce         bool
	upgradeTemplateMerge         bool
	upgradeTemplateYes           bool
)

// upgradeTemplateCmd 模板使用者升级通道：把模板演化送达本仓（受守护——
// 使用者改动受判脏闸保护，编译自检失败自动恢复）。
var upgradeTemplateCmd = &cobra.Command{
	Use:   "upgrade-template",
	Short: "升级模板平台（把上游模板演化送达本仓）",
	Long: `受守护的模板平台升级（三方八象限合并，本地修改永不被静默覆盖）：

  判脏（零网络，本地三方对拍）→ 受影响文件备份 → 接收/删除传播 →
  go.mod 依赖并集 → 清单重生成 → 配置段值回放 → 编译自检；任一步
  失败自动恢复升级前状态。

首跑（无 .mooth-origin 基线记录）：全量对拍上游 HEAD 并列出接收清单，
加 --yes 确认后执行（共有差异全量对齐——含你提交过的本地修改，确认前
零写盘）；新模板模块默认跳过（--receive-module <名> 显式接收，
后续升级同样可用该旗标接收）。

本地修改的出路（工具永不静默动你的修改）：
  --merge           判脏文件走 git 三方合并（冲突标记留工作区，
                    用你自己的 git 解决）
  --force           显式放弃本地修改（已提交形态可事后 cherry-pick 捞回）
  默认              跳过判脏文件并在报告中列明

示例:
  mooth upgrade-template
  mooth upgrade-template --tag v0.2.0
  mooth upgrade-template --dry-run
  mooth upgrade-template --source /path/to/quick-server-template
  mooth upgrade-template --receive-module notify`,
	Args: cobra.NoArgs, // 破坏性命令族：参数显式，不进交互模式
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		cwd, err := os.Getwd()
		if err != nil {
			fmt.Printf("❌ 取当前目录失败: %v\n", err)
			os.Exit(1)
		}
		if err := tmplup.Upgrade(cwd, tmplup.Options{
			Source:        upgradeTemplateSource,
			Tag:           upgradeTemplateTag,
			Branch:        upgradeTemplateBranch,
			ReceiveModule: upgradeTemplateReceiveModule,
			DryRun:        upgradeTemplateDryRun,
			Force:         upgradeTemplateForce,
			Merge:         upgradeTemplateMerge,
			Yes:           upgradeTemplateYes,
			Out:           os.Stdout,
			Verify:        finishBuild,
		}); err != nil {
			fmt.Printf("❌ 模板升级失败: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateSource, "source", "", "上游模板源（本地路径或 git URL；缺省官方模板仓）")
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateTag, "tag", "", "目标 tag（缺省=最新 tag；首跑缺省=上游 HEAD）")
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateBranch, "branch", "", "目标分支（首跑基线标注，缺省 main）")
	upgradeTemplateCmd.Flags().StringSliceVar(&upgradeTemplateReceiveModule, "receive-module", nil, "首跑跳过的新模板模块显式接收（可多次）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateDryRun, "dry-run", false, "预演：只输出变更报告，不写入")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateForce, "force", false, "显式放弃本地修改（破坏性——已提交形态可 cherry-pick 捞回）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateMerge, "merge", false, "判脏文件走 git 三方合并（冲突标记留工作区自行解决）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateYes, "yes", false, "首跑对拍的显式确认（无此旗标首跑仅报告不写盘）")
	rootCmd.AddCommand(upgradeTemplateCmd)
}
