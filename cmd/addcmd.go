package cmd

import (
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var addCmdName string

var addCmdCmd = &cobra.Command{
	Use:   "add-cmd <module>",
	Short: "给既有模块追加一次性命令",
	Long: `给 quick-server-template 的既有模块追加一个一次性命令（命令级）：
生成 internal/core/<name_snake>.go 命令体函数（Run<Pascal>(ctx, args) 骨架，
-cmd.args 以 map 参数透传）与 RegisterCommand 命令登记（Name + Run 闭包
委托 core.Run<Pascal>(ctx, args)，插命令锚之前）。

示例:
  mooth add-cmd demo --name demo-simple

命令名须为 模块:动作 或 模块-动作 形态：小写字母数字、分隔符 : - _
（如 lang:reload / example-simple）。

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
		if module == "" || addCmdName == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--name", cmdExamples["add-cmd"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddCmd(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		opts := newmod.AddCmdOptions{
			Module: module,
			Name:   addCmdName,
		}
		fmt.Printf("开始追加一次性命令:\n  模块: %s\n  命令名: %s\n", opts.Module, opts.Name)
		skipped, err := newmod.AddCmd(opts)
		if err != nil {
			fmt.Printf("❌ 追加一次性命令失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检（E 波乙）：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加一次性命令 %s（core 命令体与 Register 登记，清单不受影响）\n", opts.Module, opts.Name)
		if skipped {
			warnOrphanRegistration()
		}
	},
}

func init() {
	addCmdCmd.Flags().StringVar(&addCmdName, "name", "",
		"命令名（模块:动作 或 模块-动作，小写字母数字与 : - _，如 demo-simple）")
}

// promptForAddCmd 交互式补齐模块（Select 扫 modules/ 目录）、命令名（Input）。
func promptForAddCmd(module *string) error {
	var fields []huh.Field

	if *module == "" {
		if mods := listModulesDir(newmod.DefaultModulesDir); len(mods) > 0 {
			fields = append(fields, huh.NewSelect[string]().
				Title("请选择要追加一次性命令的模块:").
				Description("扫描 modules/ 目录下的既有模块").
				Options(huh.NewOptions(mods...)...).
				Value(module))
		} else {
			fields = append(fields, huh.NewInput().
				Title("请输入要追加一次性命令的模块名 (modules/ 下已存在):").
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

	if addCmdName == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入命令名 (模块:动作 或 模块-动作，如: demo-simple):").
			Description("将生成 internal/core/<name_snake>.go 命令体与 Register 登记").
			Value(&addCmdName).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("命令名不能为空")
				}
				return nil
			}))
	}

	if len(fields) == 0 {
		return nil
	}
	return huh.NewForm(huh.NewGroup(fields...)).Run()
}
