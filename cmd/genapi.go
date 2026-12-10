package cmd

import (
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/genapi"
	"github.com/spf13/cobra"
)

var (
	client   string
	module   string // 目标模块树名（modules/<m>）
	domain   string // 业务域（modules/<m>/<face>/<domain>/；空 = 与模块同名）
	endpoint string
	public   bool // --public：显式公开（挂裸 router；缺省挂受保护组 protected——fail-secure）

	forceOverwrite bool // --force：用生成结果覆盖内容不同的文件（覆盖前原文件备份）
	genAPIDryRun   bool // --dry-run：只列出将要写入与将会冲突的文件，不写盘
)

var genAPICmd = &cobra.Command{
	Use:   "gen-api",
	Short: "生成API代码",
	Long: `生成Go项目的API代码模板（新模块结构）。
支持生成控制器、服务层、请求/响应结构体和路由文件：
controller 落 modules/<m>/<face>/<domain>/，service 三件落
modules/<m>/internal/service/<face>/<domain>/，路由分组文件落面包。

示例:
  mooth gen-api -c admin -m order -d product -e all
  mooth gen-api -c user -m order -d order -e read
  mooth gen-api -c admin -m category -e write
  mooth gen-api -c user -m order -d product -e all --dry-run
  mooth gen-api -c user -m order -d product -e all --force

重跑时，内容与生成结果不同的已有文件默认不覆盖（报错列出这些文件）：
加 --force 覆盖（覆盖前原文件备份到 .mooth-gen-backup/<时间戳>/），或手工合并后重跑；
--dry-run 只列出将要写入与将会冲突的文件，不写入任何文件。
交互式终端下逐个询问是否覆盖，非交互环境（stdin 非 TTY 或 --no-interactive）缺 --force 即拒绝。

如果没有提供参数，将进入交互式模式询问参数。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		// 检查是否缺少必填参数，如果缺少则进入交互式模式
		if client == "" || module == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("-c 客户端、-m 模块（或交互补齐 -d/-e）", cmdExamples["gen-api"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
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

		// 调用生成器（内容不同的已有文件默认不覆盖：拒绝时错误列出文件与出路）
		report, err := generateAPI()
		if err != nil {
			fmt.Printf("❌ API生成失败: %v\n", err)
			// 已有文件写入时（如逐文件确认只同意了一部分），已写入的文件可能与
			// 保留的手写文件不配套：收尾自检照跑并打印结果，再以非零退出码结束
			if buildErr := finishBuildAfterPartialWrite(report, genAPIDryRun); buildErr != nil {
				fmt.Printf("❌ %v\n", buildErr)
			}
			os.Exit(1)
		}

		if err := finishGenAPI(report, genAPIDryRun); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
	},
}

// finishGenAPI 生成成功后的收尾：预演与没有写入任何文件（内容全部相同）时
// 没有可验证的对象，各自打印结果即结束；有文件写入时跑收尾编译自检（产物
// 保留不回滚），通过后打印一次「生成完成」——完成提示只在这里打印，生成器
// 不打印。
func finishGenAPI(report genapi.RunReport, dryRun bool) error {
	if dryRun {
		fmt.Println("✅ 预演完成：未写入任何文件")
		return nil
	}
	if len(report.Written) == 0 {
		fmt.Println("✅ 生成结果与现有文件一致，未改动任何文件")
		return nil
	}
	if err := finishBuild(); err != nil {
		return err
	}
	fmt.Println("✅ API代码生成完成！")
	return nil
}

func init() {
	// 定义命令行参数
	genAPICmd.Flags().StringVarP(&client, "client", "c", "", "面端口: user/admin/openapi")
	genAPICmd.Flags().StringVarP(&module, "module", "m", "", "目标模块树名（modules/<m>，mooth new-module 创建）")
	genAPICmd.Flags().StringVarP(&domain, "domain", "d", "", "业务域（modules/<m>/<face>/<domain>/；缺省与模块同名）")
	genAPICmd.Flags().StringVarP(&endpoint, "endpoint", "e", "all", "端点类型: all/read/write")
	genAPICmd.Flags().BoolVarP(&public, "public", "", false, "挂公开组（默认挂受保护组 protected——fail-secure 默认）")
	genAPICmd.Flags().BoolVar(&forceOverwrite, "force", false, "用生成结果覆盖内容不同的已有文件（覆盖前原文件备份到 .mooth-gen-backup/）")
	genAPICmd.Flags().BoolVar(&genAPIDryRun, "dry-run", false, "只列出将要写入与将会冲突的文件，不写入任何文件")

	// 不再标记为必填参数，因为有交互式模式
}

// validateArgs 验证命令行参数
func validateArgs() error {
	// 验证面端口
	validClients := map[string]bool{
		"admin":   true,
		"user":    true,
		"openapi": true,
	}
	if !validClients[client] {
		return fmt.Errorf("无效的面端口: %s。有效值: user, admin, openapi", client)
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

// generateAPI 生成API代码，返回落盘结果（没有写入任何文件时不做收尾自检）
func generateAPI() (genapi.RunReport, error) {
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
	info := genapi.APIInfo{
		Port:             client,
		Module:           module,
		Domain:           domain,
		Description:      getModuleDescription(domain),
		Endpoints:        endpoints,
		Public:           public,
		Force:            forceOverwrite,
		DryRun:           genAPIDryRun,
		ConfirmOverwrite: overwriteConfirm(),
	}

	// 调用生成器
	return genapi.GenerateAPIWithReport(info)
}

// finishBuildAfterPartialWrite 生成以错误结束但已有文件写入时（如逐文件确认
// 只同意了一部分）的收尾自检：已写入的文件可能与保留的手写文件不配套，编译与
// 静态检查的问题不能因为命令本来就要以非零退出码结束而不报。没有写入任何
// 文件或预演时没有可验证的对象，不跑。自检通过打印结果并返回 nil，失败返回
// 自检的错误（调用方打印后以非零退出码结束）。
func finishBuildAfterPartialWrite(report genapi.RunReport, dryRun bool) error {
	if dryRun || len(report.Written) == 0 {
		return nil
	}
	if err := finishBuild(); err != nil {
		return err
	}
	fmt.Println("✅ 收尾自检通过：已写入的文件通过编译与静态检查")
	return nil
}

// overwriteConfirm 内容不同的已有文件的逐个覆盖确认（交互形态）：TTY 且未加
// --no-interactive 时返回询问函数，同意覆盖的文件先备份再覆盖；非交互环境返回
// nil，内容不同的文件直接报错拒绝（缺 --force 即拒绝）。
func overwriteConfirm() func(string) (bool, error) {
	if !interactiveEnv() {
		return nil
	}
	return func(path string) (bool, error) {
		yes := false
		err := huh.NewForm(huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("%s 与生成结果不同，用生成结果覆盖？", path)).
				Description("选「是」：原文件先备份到 .mooth-gen-backup/ 再覆盖；选「否」：保持原文件").
				Affirmative("是").
				Negative("否").
				Value(&yes),
		)).Run()
		if err != nil {
			// 表单被中止（Ctrl+C 的 huh.ErrUserAborted 等）或出错：整次生成
			// 立即结束，不再询问后续文件、不再写盘（与缺参询问的立即退出
			// 一致；确认阶段先于任何写盘，此前同意的文件也尚未写入）
			return false, fmt.Errorf("覆盖确认中止，本次生成未写入任何文件: %w", err)
		}
		return yes, nil
	}
}

// promptForMissingArgs 交互式询问缺失的参数
func promptForMissingArgs() error {
	// 端点只在完全交互（客户端与模块都缺）且端点为默认值时询问；
	// 该判定须在交互前固定，交互后 client/module 已被补齐
	askEndpoint := client == "" && module == "" && endpoint == "all"

	fields := []huh.Field{}

	// 如果客户端为空，添加客户端选择问题
	if client == "" {
		fields = append(fields, huh.NewSelect[string]().
			Title("请选择面端口 (admin: 管理端, user: 用户端, openapi: 三方开放面):").
			Description("admin: 管理端, user: 用户端, openapi: 三方开放面").
			Options(huh.NewOptions("admin", "user", "openapi")...).
			Value(&client))
	}

	// 如果模块为空，添加模块输入问题
	if module == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入目标模块树名 (modules/ 下已由 mooth new-module 创建，如: order, approval):").
			Description("模块树名应为小写英文单词（如: order, approval）").
			Value(&module).
			Validate(func(str string) error {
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
			}))
	}

	// 如果客户端和模块都为空，添加端点选择问题（只有在交互式模式下才询问端点）
	if askEndpoint {
		fields = append(fields, huh.NewSelect[string]().
			Title("请选择端点类型 (all: 所有端点, read: 只读端点, write: 只写端点):").
			Description("all: 所有端点, read: 只读端点, write: 只写端点").
			Options(huh.NewOptions("all", "read", "write")...).
			Value(&endpoint))
	}

	if len(fields) == 0 {
		return nil
	}

	return huh.NewForm(huh.NewGroup(fields...)).Run()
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
