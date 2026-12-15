package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/gomooth/mooth/internal/preflight"
	"github.com/gomooth/mooth/internal/tmplup"
	"github.com/spf13/cobra"
)

var (
	upgradeTemplateSource         string
	upgradeTemplateTag            string
	upgradeTemplateBranch         string
	upgradeTemplateReceiveModule  []string
	upgradeTemplateDryRun         bool
	upgradeTemplateForce          bool
	upgradeTemplateMerge          bool
	upgradeTemplateYes            bool
	upgradeTemplateAllowDowngrade bool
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

判脏只看本地与上游都改过的文件。本地改过而上游未改的文件（例如自己接的
引擎接线）原样保留，不判脏，--merge 与 --force 都不触碰，报告单列
「本地改动保留」。接收数只统计上游真实变更的文件；备份以会被改写的文件
为主，go.mod、go.sum 与模块清单恒入备份。

首跑（无 .mooth/origin 基线记录；旧布局仓的根 .mooth-origin 同样认作基线，
升级成功时自动迁入新落点）：全量对拍上游 HEAD 并列出接收清单，
加 --yes 确认后执行（共有差异全量对齐——含你提交过的本地修改，确认前
零写盘）；新模板模块默认跳过（--receive-module <名> 显式接收，
后续升级同样可用该旗标接收）。

判脏文件（本地与上游都改过）的出路（工具永不静默动你的修改）：
  --merge           走 git 三方合并：报告写出「合并 N，其中冲突 M」与冲突
                    文件清单。有冲突时冲突标记留在文件里（非文本文件不
                    合并、保留本地版）、基线照常推进、命令以退出码 2 结束
                    （其余失败为 1：多数已恢复升级前状态；例外是写基线记录
                    失败——升级写入已完成、未回滚，按报错与落盘报告处置）
                    ——解决冲突后提交即可，下次升级不会再提示这些文件
  --force           判脏文件改用上游版，放弃其本地修改（已提交形态可事后
                    cherry-pick 捞回）——作用于平台权威与追加友好文件；项目
                    权威文件（CHANGELOG.md/CLAUDE.md/README.md/LICENSE.md/
                    .claude/rules/project/）不受影响
  默认              跳过并在报告中列明

目标版本低于已装基线（.mooth/origin 记录的版本）时拒绝升级——上游删掉了
较高的 tag，或 --tag 指向了旧版本；升级不做降级，确认要回到旧版本才加
--allow-downgrade（--dry-run 同样受这项检查）。

预演（--dry-run）只输出变更报告，不写任何文件（报告也不落盘）；与实际
升级一样要求工作树没有未提交改动——上次升级后还没提交时，先提交或用 git
恢复再运行。

示例:
  mooth upgrade-template
  mooth upgrade-template --tag v0.2.0
  mooth upgrade-template --dry-run
  mooth upgrade-template --source /path/to/quick-server-template
  mooth upgrade-template --receive-module notify
  mooth upgrade-template --tag v0.2.0 --allow-downgrade`,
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
			Source:         upgradeTemplateSource,
			Tag:            upgradeTemplateTag,
			Branch:         upgradeTemplateBranch,
			ReceiveModule:  upgradeTemplateReceiveModule,
			DryRun:         upgradeTemplateDryRun,
			Force:          upgradeTemplateForce,
			Merge:          upgradeTemplateMerge,
			Yes:            upgradeTemplateYes,
			AllowDowngrade: upgradeTemplateAllowDowngrade,
			Out:            os.Stdout,
			Verify:         verifyAfterUpgrade,
		}); err != nil {
			// 合并冲突不是「升级失败」：合并结果已落盘、基线已推进。清单在
			// 报告段与落盘报告里，错误只带一句结论；退出码 2 与其余失败（1）
			// 区分，脚本可据此分辨两种结局
			if errors.Is(err, tmplup.ErrMergeConflicts) {
				fmt.Printf("❌ %v\n", err)
			} else {
				fmt.Printf("❌ 模板升级失败: %v\n", err)
			}
			os.Exit(upgradeExitCode(err))
		}
	},
}

// upgradeExitCode 升级命令的退出码：合并冲突 2（结果已落盘待人工处理），
// 其余失败 1（多数已恢复升级前状态；写基线记录失败时升级写入已完成、未回滚）。
func upgradeExitCode(err error) int {
	if errors.Is(err, tmplup.ErrMergeConflicts) {
		return 2
	}
	return 1
}

// retainedNote 收尾自检报错的通用结尾：生成命令失败后产物保留不回滚。
// 升级类命令（模板升级、模块升级）相反——编译自检失败会撤回升级写入的变更，
// 这句不能原样透出。取自 preflight 的单源常量：生成侧报错与升级侧的字符串
// 切除共用同一处，不各自写字面量。
const retainedNote = preflight.RetainedNote

// verifyAfterUpgrade 模板升级的编译自检。
func verifyAfterUpgrade() error {
	return verifyAfterUpgradeOf("模板升级")
}

// verifyModuleUpgrade 模块升级的编译自检。
func verifyModuleUpgrade() error {
	return verifyAfterUpgradeOf("模块升级")
}

// verifyAfterUpgradeOf 升级类命令的编译自检。失败时报错里那句通用结尾换成
// 升级的说法：变更撤回到什么程度，由升级随后的消息交代（已恢复升级前状态，
// 或恢复失败与备份位置）。
func verifyAfterUpgradeOf(upgrade string) error {
	err := finishBuild()
	if err == nil {
		return nil
	}
	head, _, found := strings.Cut(err.Error(), retainedNote)
	if !found {
		return err
	}
	return errors.New(head + "这是" + upgrade + "的编译自检，升级写入的变更是否已撤回以本条消息开头的说明为准")
}

func init() {
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateSource, "source", "", "上游模板源（本地路径或 git URL；缺省官方模板仓）")
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateTag, "tag", "", "目标 tag（缺省=最新 tag；首跑缺省=上游 HEAD）")
	upgradeTemplateCmd.Flags().StringVar(&upgradeTemplateBranch, "branch", "", "目标分支（首跑基线标注，缺省 main）")
	upgradeTemplateCmd.Flags().StringSliceVar(&upgradeTemplateReceiveModule, "receive-module", nil, "首跑跳过的新模板模块显式接收（可多次）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateDryRun, "dry-run", false, "预演：只输出变更报告，不写任何文件（报告也不落盘；同样要求工作树无未提交改动）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateForce, "force", false, "判脏文件（本地与上游都改过）改用上游版——作用于平台权威与追加友好文件；项目权威文件（CHANGELOG.md/CLAUDE.md/README.md/LICENSE.md/.claude/rules/project/）不受影响")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateMerge, "merge", false, "判脏文件（本地与上游都改过）走 git 三方合并（有冲突时标记留在文件里、基线照常推进、退出码 2；非文本文件不合并）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateYes, "yes", false, "首跑对拍的显式确认（无此旗标首跑仅报告不写盘）")
	upgradeTemplateCmd.Flags().BoolVar(&upgradeTemplateAllowDowngrade, "allow-downgrade", false, "允许降级：目标版本低于已装基线（.mooth/origin 记录的版本）时仍然升级，把模板平台退回到旧版本（缺省拒绝；上游删掉较高的 tag 后升级会落到较低的 tag，同样适用）")
	rootCmd.AddCommand(upgradeTemplateCmd)
}
