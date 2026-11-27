// Package demo Demo 领域模块（spec §8）：模块资产私有，
// 其他模块仅可经 facade.go 的只读接口消费；装配入口由 modules/modules.go 清单调用。
package demo

import (
	"context"
	"log/slog"

	"github.com/gomooth/mq"
	"server-api/internal/global"
	"server-api/internal/registry"
	"server-api/modules/demo/consumer"
	"server-api/modules/demo/internal/core"
)

// Register 装配入口：登记面/任务/命令/消费者（由 modules/modules.go 清单调用）。
func Register() {

	// 定时任务示例：每 10 分钟执行（业务入口在 internal/core）
	registry.RegisterJob(registry.Job{
		Name: "demo.simple",
		Spec: "*/10 * * * *",
		Run:  core.RunDemo,
	})

	// 一次性命令示例：-mode=cmd -cmd.name=demo-simple -cmd.args=key:value
	registry.RegisterCommand(registry.Command{
		Name: "demo-simple",
		Run: func(ctx context.Context, args map[string]string) error {
			slog.DebugContext(ctx, "demo simple command", "args", args)
			return core.RunDemo(ctx)
		},
	})

	// NOTE: 新面登记加在此处之前
	// NOTE: 新任务登记加在此处之前
	// NOTE: 新命令登记加在此处之前
	// demo.events 消费者：redis 引擎（业务处理在面 consumer/）
	registry.RegisterConsumer(registry.Consumer{
		Engine: "redis",
		Topic:  core.TopicDemoEvents,
		Handle: bridgeHandler(consumer.DemoEventsHandler),
	})

	// NOTE: 新消费者登记加在此处之前

	registerMigration()

	// 模块资源释放挂进 global 释放链（LIFO）
	global.RegisterRelease(func(_ context.Context) error { return Release() })
}

// Release 释放模块资源（当前无模块级资源）。
func Release() error {
	return nil
}

// bridgeHandler 将 mq.IHandler 适配为 registry 的归一化 Handle 签名。
func bridgeHandler(h mq.IHandler) func(ctx context.Context, topic string, payload []byte) error {
	return func(ctx context.Context, topic string, payload []byte) error {
		return h.Handle(ctx, mq.Message{Data: payload, Queue: topic})
	}
}
