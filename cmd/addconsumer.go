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
	addConsumerTopic  string
	addConsumerEngine string
	addConsumerGroup  string
)

var addConsumerCmd = &cobra.Command{
	Use:   "add-consumer <module>",
	Short: "给既有模块追加消费者",
	Long: `给 quick-server-template 的既有模块追加一个消费者（topic 级）：
生成面 consumer/ 引擎无关处理器、core 词汇表 topic 常量与 Register 消费登记。

示例:
  mooth add-consumer demo --topic demo.events
  mooth add-consumer order --topic order.created --engine kafka --group order-recorder

引擎合法值: redis(缺省), kafka, httpsqs, rabbitmq；--group 仅 kafka 引擎合法。
topic 只能含小写字母数字与 . _ -（如 demo.events）。

如果没有提供参数，将进入交互式模式询问参数。`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		module := ""
		if len(args) > 0 {
			module = args[0]
		}

		// 缺省参数进入交互式模式
		if module == "" || addConsumerTopic == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := promptForAddConsumer(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		opts := newmod.AddConsumerOptions{
			Module: module,
			Topic:  addConsumerTopic,
			Engine: addConsumerEngine,
			Group:  addConsumerGroup,
		}
		fmt.Printf("开始追加消费者:\n  模块: %s\n  topic: %s\n  引擎: %s\n", opts.Module, opts.Topic, engineSummary(opts.Engine))
		if err := newmod.AddConsumer(opts); err != nil {
			fmt.Printf("❌ 追加消费者失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加消费者 %s（处理器/常量/登记已就位，清单不受影响）\n", opts.Module, opts.Topic)
	},
}

func init() {
	addConsumerCmd.Flags().StringVar(&addConsumerTopic, "topic", "",
		"消费 topic（小写字母数字与 . _ -，如 demo.events）")
	addConsumerCmd.Flags().StringVar(&addConsumerEngine, "engine", "",
		"消费引擎: redis(缺省), kafka, httpsqs, rabbitmq")
	addConsumerCmd.Flags().StringVar(&addConsumerGroup, "group", "",
		"消费者组（仅 kafka 引擎合法）")
}

// promptForAddConsumer 交互式补齐模块（Select 扫 modules/ 目录）、引擎（Select，
// redis 缺省）、topic（Input）；engine=kafka 且未给 group 时二次表单补 group。
func promptForAddConsumer(module *string) error {
	var (
		engine string
		fields []huh.Field
	)

	if *module == "" {
		if mods := listModulesDir(newmod.DefaultModulesDir); len(mods) > 0 {
			fields = append(fields, huh.NewSelect[string]().
				Title("请选择要追加消费者的模块:").
				Description("扫描 modules/ 目录下的既有模块").
				Options(huh.NewOptions(mods...)...).
				Value(module))
		} else {
			fields = append(fields, huh.NewInput().
				Title("请输入要追加消费者的模块名 (modules/ 下已存在):").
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

	if addConsumerEngine == "" {
		fields = append(fields, huh.NewSelect[string]().
			Title("请选择消费者引擎:").
			Description("redis 为缺省引擎；kafka 可补 consumer group").
			Options(huh.NewOptions("redis", "kafka", "httpsqs", "rabbitmq")...).
			Value(&engine))
	}

	if addConsumerTopic == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入消费 topic (小写字母数字与 . _ -，如: demo.events):").
			Description("将生成 consumer/<snake>.go 处理器与 core.Topic 常量").
			Value(&addConsumerTopic).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("topic 不能为空")
				}
				return nil
			}))
	}

	if len(fields) == 0 {
		return nil
	}
	if err := huh.NewForm(huh.NewGroup(fields...)).Run(); err != nil {
		return err
	}
	if addConsumerEngine == "" {
		addConsumerEngine = engine
	}

	// kafka 时补 group（依赖引擎答案，二次表单）
	if addConsumerEngine == "kafka" && addConsumerGroup == "" {
		if err := huh.NewForm(huh.NewGroup(huh.NewInput().
			Title("请输入 consumer group (kafka 消费组，可留空):").
			Value(&addConsumerGroup))).Run(); err != nil {
			return err
		}
	}
	return nil
}

// listModulesDir 扫描 modules/ 目录下的子目录名（交互式模块选择用；字母序）。
func listModulesDir(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var mods []string
	for _, e := range entries {
		if e.IsDir() {
			mods = append(mods, e.Name())
		}
	}
	return mods
}

// engineSummary 引擎展示（空串按缺省 redis 归一）。
func engineSummary(engine string) string {
	if engine == "" {
		return "redis(缺省)"
	}
	return engine
}
