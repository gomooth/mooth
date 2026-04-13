package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/gomooth/mooth/internal/apigen"
	"github.com/spf13/cobra"
)

var (
	client   string
	module   string
	endpoint string
)

var apigenCmd = &cobra.Command{
	Use:   "apigen",
	Short: "生成API代码",
	Long: `生成Go项目的API代码模板。
支持生成控制器、服务层、请求/响应结构体和路由文件。

示例:
  mooth apigen -client=admin -module=product -endpoint=all
  mooth apigen -client=user -module=order -endpoint=read
  mooth apigen -client=admin -module=category -endpoint=write

如果没有提供参数，将进入交互式模式询问参数。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 检查是否缺少必填参数，如果缺少则进入交互式模式
		if client == "" || module == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := promptForMissingArgs(); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		if err := validateArgs(); err != nil {
			fmt.Printf("❌ 参数验证失败: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("开始生成API代码:\n")
		fmt.Printf("  客户端: %s\n", client)
		fmt.Printf("  模块: %s\n", module)
		fmt.Printf("  端点类型: %s\n", endpoint)

		// 调用生成器
		if err := generateAPI(); err != nil {
			fmt.Printf("❌ API生成失败: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("✅ API代码生成完成！")
	},
}

func init() {
	// 定义命令行参数
	apigenCmd.Flags().StringVarP(&client, "client", "c", "", "客户端类型: admin/user")
	apigenCmd.Flags().StringVarP(&module, "module", "m", "", "模块名称（小写，单数形式）")
	apigenCmd.Flags().StringVarP(&endpoint, "endpoint", "e", "all", "端点类型: all/read/write")

	// 不再标记为必填参数，因为有交互式模式
}

// validateArgs 验证命令行参数
func validateArgs() error {
	// 验证客户端类型
	validClients := map[string]bool{
		"admin": true,
		"user":  true,
	}
	if !validClients[client] {
		return fmt.Errorf("无效的客户端类型: %s。有效值: admin, user", client)
	}

	// 验证模块名称（只能包含小写字母）
	for _, r := range module {
		if r < 'a' || r > 'z' {
			return fmt.Errorf("模块名称只能包含小写字母: %s", module)
		}
	}

	// 验证端点类型
	validEndpoints := map[string]bool{
		"all":   true,
		"read":  true,
		"write": true,
	}
	if !validEndpoints[endpoint] {
		return fmt.Errorf("无效的端点类型: %s。有效值: all, read, write", endpoint)
	}

	return nil
}

// generateAPI 生成API代码
func generateAPI() error {
	// 根据端点类型确定要生成的端点
	endpoints := map[string]bool{}
	switch endpoint {
	case "all":
		endpoints = map[string]bool{
			"paginate": true,
			"create":   true,
			"detail":   true,
			"modify":   true,
			"delete":   true,
		}
	case "read":
		endpoints = map[string]bool{
			"paginate": true,
			"detail":   true,
		}
	case "write":
		endpoints = map[string]bool{
			"create": true,
			"modify": true,
			"delete": true,
		}
	}

	// 创建API信息
	info := apigen.APIInfo{
		Port:        client,
		Module:      module,
		Description: getModuleDescription(module),
		Endpoints:   endpoints,
	}

	// 调用生成器
	return apigen.GenerateAPI(info)
}

// promptForMissingArgs 交互式询问缺失的参数
func promptForMissingArgs() error {
	questions := []*survey.Question{}

	// 如果客户端为空，添加客户端选择问题
	if client == "" {
		questions = append(questions, &survey.Question{
			Name: "client",
			Prompt: &survey.Select{
				Message: "请选择客户端类型 (admin: 管理员端, user: 用户端):",
				Options: []string{"admin", "user"},
				Default: "admin",
				Help:    "admin: 管理员端, user: 用户端",
			},
			Validate: survey.Required,
		})
	}

	// 如果模块为空，添加模块输入问题
	if module == "" {
		questions = append(questions, &survey.Question{
			Name: "module",
			Prompt: &survey.Input{
				Message: "请输入模块名称 (小写英文单词，单数形式，如: product, order, user):",
				Help:    "模块名称应为小写英文单词，单数形式（如: product, order, user）",
			},
			Validate: func(val interface{}) error {
				str, ok := val.(string)
				if !ok {
					return fmt.Errorf("模块名称必须是字符串")
				}
				if str == "" {
					return fmt.Errorf("模块名称不能为空")
				}
				// 验证只能包含小写字母
				for _, r := range str {
					if r < 'a' || r > 'z' {
						return fmt.Errorf("模块名称只能包含小写字母")
					}
				}
				return nil
			},
		})
	}

	// 如果客户端和模块都为空，添加端点选择问题（只有在交互式模式下才询问端点）
	if client == "" && module == "" && endpoint == "all" {
		questions = append(questions, &survey.Question{
			Name: "endpoint",
			Prompt: &survey.Select{
				Message: "请选择端点类型 (all: 所有端点, read: 只读端点, write: 只写端点):",
				Options: []string{"all", "read", "write"},
				Default: "all",
				Help:    "all: 所有端点, read: 只读端点, write: 只写端点",
			},
		})
	}

	if len(questions) == 0 {
		return nil
	}

	answers := struct {
		Client   string `survey:"client"`
		Module   string `survey:"module"`
		Endpoint string `survey:"endpoint"`
	}{}

	// 设置现有值
	if client != "" {
		answers.Client = client
	}
	if module != "" {
		answers.Module = module
	}
	if endpoint != "" && endpoint != "all" {
		answers.Endpoint = endpoint
	}

	// 执行询问
	if err := survey.Ask(questions, &answers); err != nil {
		return err
	}

	// 更新变量
	if client == "" {
		client = answers.Client
	}
	if module == "" {
		module = answers.Module
	}
	// 只有在交互式模式下才更新端点（即客户端和模块都为空时）
	if client == "" && module == "" && endpoint == "all" {
		endpoint = answers.Endpoint
	}

	return nil
}

// getModuleDescription 根据模块名称获取中文描述
func getModuleDescription(module string) string {
	descriptions := map[string]string{
		"product":  "商品管理",
		"order":    "订单管理",
		"user":     "用户管理",
		"category": "分类管理",
		"article":  "文章管理",
		"comment":  "评论管理",
		"tag":      "标签管理",
		"file":     "文件管理",
		"config":   "配置管理",
		"log":      "日志管理",
	}

	if desc, ok := descriptions[module]; ok {
		return desc
	}

	// 默认描述：模块名 + 管理
	return strings.Title(module) + "管理"
}
