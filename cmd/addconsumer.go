package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/engineenable"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var (
	addConsumerTopic      string
	addConsumerEngine     string
	addConsumerKafkaGroup string
)

var addConsumerCmd = &cobra.Command{
	Use:   "add-consumer <module>",
	Short: "给既有模块追加消费者",
	Long: `给 quick-server-template 的既有模块追加一个消费者（topic 级）：
生成面 consumer/ 引擎无关处理器、core 词汇表 topic 常量与 Register 消费登记。

示例:
  mooth add-consumer demo --topic demo.events
  mooth add-consumer order --topic order.created --engine kafka --kafka-group order-recorder

引擎合法值: redis(缺省), kafka, httpsqs, rabbitmq（非 redis 引擎自动连带启用模板仓
接线：go get + engines.go 注册块 + go mod tidy + 配置段，并在仓根 .mooth-engines.toml
登记归属——使用它的模块全部退役后，remove-module 自动拆除接线）；--kafka-group 需
--engine kafka（名即规则：该参数仅 kafka 有效）。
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
		if module == "" || addConsumerTopic == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--topic", cmdExamples["add-consumer"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddConsumer(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		// 廉价校验前移：引擎连带启用会改写模板仓（go get + engines.go 插块 +
		// tidy + config 追加 + 仓根归属文件），全部参数先经校验——非法引擎名/
		// topic 字符集/--kafka-group 配非 kafka 引擎/模块不存在在任何接线写入
		// 之前被拒（含非 qst 根目录时非法引擎名不再误导报「非模板仓根」）
		if err := prevalidateAdd(module, addConsumerTopic, addConsumerEngine, addConsumerKafkaGroup); err != nil {
			fmt.Printf("❌ 参数校验失败: %v\n", err)
			os.Exit(1)
		}

		// 引擎连带启用：引擎先行、模块文件后写——非 redis 引擎先接线模板仓并登记
		// 本模块的归属，失败即中止（模块侧未动）
		if err := ensureEngineEnabled(addConsumerEngine, module); err != nil {
			fmt.Printf("❌ 引擎连带启用失败: %v\n", err)
			os.Exit(1)
		}

		opts := newmod.AddConsumerOptions{
			Module: module,
			Topic:  addConsumerTopic,
			Engine: addConsumerEngine,
			Group:  addConsumerKafkaGroup,
		}
		fmt.Printf("开始追加消费者:\n  模块: %s\n  topic: %s\n  引擎: %s\n", opts.Module, opts.Topic, engineSummary(opts.Engine))
		if err := newmod.AddConsumer(opts); err != nil {
			fmt.Printf("❌ 追加消费者失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加消费者 %s（处理器/常量/登记已就位，清单不受影响）\n", opts.Module, opts.Topic)
	},
}

func init() {
	addConsumerCmd.Flags().StringVar(&addConsumerTopic, "topic", "",
		"消费 topic（小写字母数字与 . _ -，如 demo.events）")
	addConsumerCmd.Flags().StringVar(&addConsumerEngine, "engine", "",
		"消费引擎: redis(缺省), kafka, httpsqs, rabbitmq（非 redis 时连带启用接线）")
	addConsumerCmd.Flags().StringVar(&addConsumerKafkaGroup, "kafka-group", "",
		"kafka 消费者组（需 --engine kafka；名即规则——仅 kafka 有效）")
}

// promptForAddConsumer 交互式补齐模块（Select 扫 modules/ 目录）、引擎（Select，
// redis 缺省）、topic（Input）；engine=kafka 且未给 kafka group 时二次表单补齐。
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

	// kafka 时补 consumer group（依赖引擎答案，二次表单；仅此时询问）
	if addConsumerEngine == "kafka" && addConsumerKafkaGroup == "" {
		if err := huh.NewForm(huh.NewGroup(huh.NewInput().
			Title("请输入 consumer group (kafka 消费组，可留空):").
			Value(&addConsumerKafkaGroup))).Run(); err != nil {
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

// prevalidateAdd 廉价参数校验前移（add-consumer/add-producer 共用）：
// 引擎连带启用（ensureEngineEnabled）会改写模板仓（go get + engines.go 插块 +
// go mod tidy + 两 config 追加 + 仓根归属文件），校验必须先行——非法引擎名/topic 字符集/
// --kafka-group 配非 kafka 引擎/模块不存在在任何接线写入之前被拒。校验逻辑
// 复用而非复制：引擎与 topic 复用 newmod 导出的 ResolveEngine/ValidateTopic
// （与模块侧生成 AddConsumer/AddProducer 同源同错误口径）；--kafka-group 规则
// （kafka-group 属 add-consumer）与模块存在性在 newmod 侧为内联检查（无可导出
// 函数），此处 cmd 层薄实现、错误措辞对齐。producer 无 --kafka-group（传空）。
// 校验顺序与 AddConsumer 一致（引擎→kafka-group→topic→模块），错误优先级
// 不因前移而漂移。
func prevalidateAdd(module, topic, engine, kafkaGroup string) error {
	eng, err := newmod.ResolveEngine(engine)
	if err != nil {
		return err
	}
	if kafkaGroup != "" && eng != "kafka" {
		return fmt.Errorf("--kafka-group 需 --engine kafka（当前引擎 %s）", eng)
	}
	if err := newmod.ValidateTopic(topic); err != nil {
		return err
	}
	if st, err := os.Stat(filepath.Join(newmod.DefaultModulesDir, module)); err != nil || !st.IsDir() {
		return fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）",
			module, filepath.Join(newmod.DefaultModulesDir, module))
	}
	return nil
}

// ensureEngineEnabled 引擎连带启用门（add-consumer/add-producer 共用）：引擎
// 非 redis（含交互式补齐值）时先读 cwd 下 engines.go 判断接线态（IsEnabled），
// 未接线则 Enable(".") 连带启用（go get + engines.go 注册块 + go mod tidy + 配置段）。
// 两种情况都把模块 module 登记为该引擎接线的使用方（仓根归属文件）：模块退役时
// 据此拆除无人使用的接线。已接线（别的模块连带启用过，或手工接线）只补登记，
// 不重复接线。
// engines.go 读不到（非模板仓根）时 redis 照常放行（前置短路）、非 redis 报错引导
// 回 qst 仓根执行。引擎先行、模块文件后写：此处失败即中止，模块侧未动。
func ensureEngineEnabled(engine, module string) error {
	if engine == "" || engine == "redis" {
		return nil // redis 为缺省引擎，模板已接线
	}
	src, err := os.ReadFile(engineenable.EnginesRelPath)
	if err != nil {
		return fmt.Errorf("当前目录读不到 %s（非模板仓根）: %w\n非 redis 引擎的连带启用须在 qst 仓根目录执行（mooth 不跨目录改模板仓）",
			engineenable.EnginesRelPath, err)
	}
	if engineenable.IsEnabled(string(src), engine) {
		if err := engineenable.AddOwner(".", engine, module); err != nil {
			return err
		}
	} else {
		fmt.Printf("🔗 引擎 %s 未接线，连带启用模板仓（go get + engines.go 注册块 + go mod tidy + 配置段）...\n", engine)
		if err := engineenable.Enable(".", engine, module); err != nil {
			return err
		}
	}
	fmt.Printf("📝 引擎 %s 的接线归属已登记到 %s（模块 %s；使用它的模块全部退役后，接线随之拆除）\n",
		engine, engineenable.OwnersFile, module)
	return nil
}
