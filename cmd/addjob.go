package cmd

import (
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var (
	addJobName string
	addJobSpec string
)

var addJobCmd = &cobra.Command{
	Use:   "add-job <module>",
	Short: "给既有模块追加定时任务",
	Long: `给 quick-server-template 的既有模块追加一个定时任务（任务级）：
生成 internal/core/<name_snake>.go 任务函数（Run<Pascal> 骨架）与
Register 任务登记（Name/Spec/Run: core.Run<Pascal>，插任务锚之前）。

示例:
  mooth add-job demo --name demo.cleanup --spec "*/10 * * * *"

任务名须为 模块.动作 形态：小写字母数字与点、至少两段（如 demo.cleanup）；
spec 为 cron 调度表达式，非空即可（语法不强校验，运行期 crontab 报错兜底）。

如果没有提供参数，将进入交互式模式询问参数。`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍（E 波甲）：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		module := ""
		if len(args) > 0 {
			module = args[0]
		}

		// 缺省参数进入交互式模式
		if module == "" || addJobName == "" || addJobSpec == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--name、--spec", cmdExamples["add-job"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddJob(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		opts := newmod.AddJobOptions{
			Module: module,
			Name:   addJobName,
			Spec:   addJobSpec,
		}
		fmt.Printf("开始追加定时任务:\n  模块: %s\n  任务名: %s\n  spec: %s\n", opts.Module, opts.Name, opts.Spec)
		skipped, err := newmod.AddJob(opts)
		if err != nil {
			fmt.Printf("❌ 追加定时任务失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检（E 波乙）：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加定时任务 %s（core 任务函数与 Register 登记已就位，清单不受影响）\n", opts.Module, opts.Name)
		if skipped {
			warnOrphanRegistration()
		}
	},
}

func init() {
	addJobCmd.Flags().StringVar(&addJobName, "name", "",
		"任务名（模块.动作，小写字母数字与点，如 demo.cleanup）")
	addJobCmd.Flags().StringVar(&addJobSpec, "spec", "",
		"cron 调度表达式（如 \"*/10 * * * *\"；非空即可，运行期兜底校验）")
}

// warnOrphanRegistration 孤儿登记警告（add-job/add-cmd 共用——收敛前两处
// 逐字重复）：模块已有同名登记、本次跳过插入时，新生成的 Run 函数未被接线，
// 需人工核验既有登记的 Run 字段（措辞与 docs/module-additions.md 的孤儿路径
// 说明一致）。
func warnOrphanRegistration() {
	fmt.Printf("⚠️  注意：模块已有同名登记（本次跳过插入），新生成的 Run 函数未被接线——请核验既有登记的 Run 字段\n")
}

// promptForAddJob 交互式补齐模块（Select 扫 modules/ 目录）、任务名（Input）、
// spec（Input）。
func promptForAddJob(module *string) error {
	var fields []huh.Field

	if *module == "" {
		if mods := listModulesDir(newmod.DefaultModulesDir); len(mods) > 0 {
			fields = append(fields, huh.NewSelect[string]().
				Title("请选择要追加定时任务的模块:").
				Description("扫描 modules/ 目录下的既有模块").
				Options(huh.NewOptions(mods...)...).
				Value(module))
		} else {
			fields = append(fields, huh.NewInput().
				Title("请输入要追加定时任务的模块名 (modules/ 下已存在):").
				Description("模块须已由 mooth new-module 创建").
				Value(module).
				Validate(func(s string) error {
					if strings.TrimSpace(s) == "" {
						return fmt.Errorf("模块名不能为空")
					}
					return nil
				}))
		}
	}

	if addJobName == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入任务名 (模块.动作，如: demo.cleanup):").
			Description("将生成 internal/core/<name_snake>.go 任务函数与 Register 登记").
			Value(&addJobName).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("任务名不能为空")
				}
				return nil
			}))
	}

	if addJobSpec == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入 cron 调度表达式 (如: */10 * * * *):").
			Description("语法不强校验，运行期 crontab 报错兜底").
			Value(&addJobSpec).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("spec 不能为空")
				}
				return nil
			}))
	}

	if len(fields) == 0 {
		return nil
	}
	return huh.NewForm(huh.NewGroup(fields...)).Run()
}
