package cmd

import (
	"fmt"
	"os"

	"github.com/AlecAivazis/survey/v2"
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
		module := ""
		if len(args) > 0 {
			module = args[0]
		}

		// 缺省参数进入交互式模式
		if module == "" || addFaceName == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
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
		fmt.Printf("✅ 模块 %s 已补 %s 面，清单已重生成\n", opts.Module, opts.Face)
	},
}

func init() {
	addFaceCmd.Flags().StringVarP(&addFaceName, "face", "f", "",
		"要补的面: user,admin,openapi,job,consumer（单值）")
}

// promptForAddFaceArgs 交互式补齐模块名与面。
func promptForAddFaceArgs(module *string) error {
	questions := []*survey.Question{}

	if *module == "" {
		questions = append(questions, &survey.Question{
			Name: "module",
			Prompt: &survey.Input{
				Message: "请输入要补面的模块名 (modules/ 下已存在):",
				Help:    "模块须已由 mooth new-module 创建",
			},
			Validate: survey.Required,
		})
	}

	if addFaceName == "" {
		faceOptions := make([]string, len(newmod.AllFaces))
		for i, f := range newmod.AllFaces {
			faceOptions[i] = string(f)
		}
		questions = append(questions, &survey.Question{
			Name: "face",
			Prompt: &survey.Select{
				Message: "请选择要补的面:",
				Options: faceOptions,
				Help:    "user/admin/openapi 为 HTTP 面；job 为定时任务与命令；consumer 为消息消费者",
			},
			Validate: survey.Required,
		})
	}

	if len(questions) == 0 {
		return nil
	}

	answers := struct {
		Module string `survey:"module"`
		Face   string `survey:"face"`
	}{}
	if err := survey.Ask(questions, &answers); err != nil {
		return err
	}
	if *module == "" {
		*module = answers.Module
	}
	if addFaceName == "" {
		addFaceName = answers.Face
	}
	return nil
}
