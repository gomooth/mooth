package cmd

import (
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var addFaceName string

var addFaceCmd = &cobra.Command{
	Use:   "add-face <module>",
	Short: "给既有模块补面",
	Long: `给 quick-server-template 的既有模块补一个面（面包 + 能力包 + 登记追加 + 清单重生成）。

示例:
  mooth add-face demo --face consumer
  mooth add-face approval --face admin

面合法值: user, admin, openapi, job, consumer（一次补一面）。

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
		if module == "" || addFaceName == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--face", cmdExamples["add-face"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddFaceArgs(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		face, err := newmod.ParseFaces(addFaceName)
		if err != nil || len(face) != 1 {
			fmt.Printf("❌ 参数验证失败: add-face 一次只补一面（--face 单值，合法值: user,admin,openapi,job,consumer）\n")
			if err != nil {
				fmt.Printf("   %v\n", err)
			}
			os.Exit(1)
		}

		opts := newmod.AddFaceOptions{Module: module, Face: face[0]}
		fmt.Printf("开始补面:\n  模块: %s\n  面: %s\n", opts.Module, opts.Face)
		if err := newmod.AddFace(opts); err != nil {
			fmt.Printf("❌ 补面失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检（E 波乙）：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已补 %s 面，清单已重生成\n", opts.Module, opts.Face)
	},
}

func init() {
	addFaceCmd.Flags().StringVarP(&addFaceName, "face", "f", "",
		"要补的面: user,admin,openapi,job,consumer（单值）")
}

// promptForAddFaceArgs 交互式补齐模块名与面。
func promptForAddFaceArgs(module *string) error {
	var (
		face   string
		fields []huh.Field
	)

	if *module == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入要补面的模块名 (modules/ 下已存在):").
			Description("模块须已由 mooth new-module 创建").
			Value(module).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("模块名不能为空")
				}
				return nil
			}))
	}

	if addFaceName == "" {
		faceOptions := make([]string, len(newmod.AllFaces))
		for i, f := range newmod.AllFaces {
			faceOptions[i] = string(f)
		}
		fields = append(fields, huh.NewSelect[string]().
			Title("请选择要补的面:").
			Description("user/admin/openapi 为 HTTP 面；job 为定时任务与命令；consumer 为消息消费者").
			Options(huh.NewOptions(faceOptions...)...).
			Value(&face))
	}

	if len(fields) == 0 {
		return nil
	}

	if err := huh.NewForm(huh.NewGroup(fields...)).Run(); err != nil {
		return err
	}

	if addFaceName == "" {
		addFaceName = face
	}
	return nil
}
