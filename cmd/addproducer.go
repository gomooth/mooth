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
	addProducerTopic  string
	addProducerEngine string
)

var addProducerCmd = &cobra.Command{
	Use:   "add-producer <module>",
	Short: "给既有模块追加生产者发送函数",
	Long: `给 quick-server-template 的既有模块追加一个生产者发送函数（topic 级）：
生成 core/producer.go 薄发送函数与 core 词汇表 topic 常量（已存在复用）。

示例:
  mooth add-producer demo --topic demo.events
  mooth add-producer order --topic order.created --engine kafka

引擎合法值: redis(缺省), kafka, httpsqs, rabbitmq（非 redis 引擎自动连带启用模板仓
接线：go get + engines.go 注册块 + go mod tidy + 配置段，并在仓根 .mooth-engines.toml
登记归属——使用它的模块全部退役后，remove-module 自动拆除接线）；生产端无 Register
登记——引擎选择归 [producer] 配置。
topic 只能含小写字母数字与 . _ -（如 demo.events）。

如果没有提供参数，将进入交互式模式询问参数。`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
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
		if module == "" || addProducerTopic == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--topic", cmdExamples["add-producer"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddProducer(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		// 廉价校验前移：引擎连带启用会改写模板仓，全部参数先经校验（生产端无
		// --kafka-group，传空）——非法引擎名/topic 字符集/模块
		// 不存在在任何接线写入之前被拒
		if err := prevalidateAdd(module, addProducerTopic, addProducerEngine, ""); err != nil {
			fmt.Printf("❌ 参数校验失败: %v\n", err)
			os.Exit(1)
		}

		// 引擎连带启用：引擎先行、模块文件后写——非 redis 引擎先接线模板仓并登记
		// 本模块的归属，失败即中止（模块侧未动）
		if err := ensureEngineEnabled(addProducerEngine, module); err != nil {
			fmt.Printf("❌ 引擎连带启用失败: %v\n", err)
			os.Exit(1)
		}

		opts := newmod.AddProducerOptions{
			Module: module,
			Topic:  addProducerTopic,
			Engine: addProducerEngine,
		}
		fmt.Printf("开始追加生产者:\n  模块: %s\n  topic: %s\n  引擎: %s\n", opts.Module, opts.Topic, engineSummary(opts.Engine))
		if err := newmod.AddProducer(opts); err != nil {
			fmt.Printf("❌ 追加生产者失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加生产者发送函数 %s（core/producer.go 与词汇表常量已就位，Register 不变）\n", opts.Module, opts.Topic)
	},
}

func init() {
	addProducerCmd.Flags().StringVar(&addProducerTopic, "topic", "",
		"生产 topic（小写字母数字与 . _ -，如 demo.events）")
	addProducerCmd.Flags().StringVar(&addProducerEngine, "engine", "",
		"生产引擎: redis(缺省), kafka, httpsqs, rabbitmq（非 redis 时连带启用接线）")
}

// promptForAddProducer 交互式补齐模块（Select 扫 modules/ 目录）、引擎（Select，
// redis 缺省）、topic（Input）。
func promptForAddProducer(module *string) error {
	var (
		engine string
		fields []huh.Field
	)

	if *module == "" {
		if mods := listModulesDir(newmod.DefaultModulesDir); len(mods) > 0 {
			fields = append(fields, huh.NewSelect[string]().
				Title("请选择要追加生产者的模块:").
				Description("扫描 modules/ 目录下的既有模块").
				Options(huh.NewOptions(mods...)...).
				Value(module))
		} else {
			fields = append(fields, huh.NewInput().
				Title("请输入要追加生产者的模块名 (modules/ 下已存在):").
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

	if addProducerEngine == "" {
		fields = append(fields, huh.NewSelect[string]().
			Title("请选择生产引擎:").
			Description("redis 为缺省引擎；非 redis 选中时自动连带启用接线").
			Options(huh.NewOptions("redis", "kafka", "httpsqs", "rabbitmq")...).
			Value(&engine))
	}

	if addProducerTopic == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入生产 topic (小写字母数字与 . _ -，如: demo.events):").
			Description("将生成 core/producer.go 发送函数与 core.Topic 常量").
			Value(&addProducerTopic).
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
	if addProducerEngine == "" {
		addProducerEngine = engine
	}
	return nil
}
