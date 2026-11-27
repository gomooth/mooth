package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/AlecAivazis/survey/v2"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var (
	newModuleFaces      string
	newModuleEcodeStart int
)

var newModuleCmd = &cobra.Command{
	Use:   "new-module <name>",
	Short: "生成新领域模块",
	Long: `在 quick-server-template 的 modules/ 下生成整棵领域模块子树并重生成模块清单。

示例:
  mooth new-module order --faces user,admin
  mooth new-module approval --faces user,admin,job --ecode-start 7
  mooth new-module sync --faces consumer

面集合合法值: user, admin, openapi, job, consumer（可多选）。
--ecode-start 缺省 0 = 自动扫描分配下一空号段（5-9）。

如果没有提供参数，将进入交互式模式询问参数。`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		name := ""
		if len(args) > 0 {
			name = args[0]
		}

		// 缺省参数进入交互式模式（沿用仓内交互风格）
		if name == "" || newModuleFaces == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := promptForNewModuleArgs(&name); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		faces, err := newmod.ParseFaces(newModuleFaces)
		if err != nil {
			fmt.Printf("❌ 参数验证失败: %v\n", err)
			os.Exit(1)
		}

		opts := newmod.Options{
			Name:       name,
			Faces:      faces,
			EcodeStart: newModuleEcodeStart,
		}
		if err := opts.Validate(); err != nil {
			fmt.Printf("❌ 参数验证失败: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("开始生成模块:\n  模块: %s\n  面: %s\n", opts.Name, facesSummary(faces))

		if err := newmod.Render(opts); err != nil {
			fmt.Printf("❌ 模块生成失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块树已生成: %s\n", filepath.Join("modules", opts.Name))

		modulesDir := newmod.DefaultModulesDir
		if opts.ModulesDir != "" {
			modulesDir = opts.ModulesDir
		}
		if err := newmod.RegenManifest(modulesDir); err != nil {
			fmt.Printf("❌ 模块清单重生成失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块清单已重生成: %s\n", filepath.Join(modulesDir, "modules.go"))
		fmt.Println("🎉 新模块创建完成！")
	},
}

func init() {
	newModuleCmd.Flags().StringVarP(&newModuleFaces, "faces", "f", "",
		"面集合（逗号分隔）: user,admin,openapi,job,consumer")
	newModuleCmd.Flags().IntVar(&newModuleEcodeStart, "ecode-start", 0,
		"ecode 号段（千位）: 0=自动分配，或 5-9")
}

// promptForNewModuleArgs 交互式补齐模块名与面集合。
func promptForNewModuleArgs(name *string) error {
	questions := []*survey.Question{}

	if *name == "" {
		questions = append(questions, &survey.Question{
			Name: "name",
			Prompt: &survey.Input{
				Message: "请输入模块名 (小写字母数字，如: order, approval):",
				Help:    "模块名将成为包名与 modules/ 下的目录名",
			},
			Validate: survey.Required,
		})
	}

	if newModuleFaces == "" {
		faceOptions := make([]string, len(newmod.AllFaces))
		for i, f := range newmod.AllFaces {
			faceOptions[i] = string(f)
		}
		questions = append(questions, &survey.Question{
			Name: "faces",
			Prompt: &survey.MultiSelect{
				Message: "请选择模块的面（可多选）:",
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
		Name  string   `survey:"name"`
		Faces []string `survey:"faces"`
	}{}
	if err := survey.Ask(questions, &answers); err != nil {
		return err
	}

	if *name == "" {
		*name = answers.Name
	}
	if newModuleFaces == "" {
		faceStr := ""
		for i, f := range answers.Faces {
			if i > 0 {
				faceStr += ","
			}
			faceStr += f
		}
		newModuleFaces = faceStr
	}
	return nil
}

// facesSummary 面集合展示（逗号拼接）。
func facesSummary(faces []newmod.Face) string {
	out := ""
	for i, f := range faces {
		if i > 0 {
			out += ", "
		}
		out += string(f)
	}
	return out
}
