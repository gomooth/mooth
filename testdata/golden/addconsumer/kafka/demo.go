// Package demo Demo 领域模块（spec §8）：模块资产私有，
// 其他模块仅可经 facade.go 的只读接口消费；装配入口由 modules/modules.go 清单调用。
package demo

import (
	"context"

	"server-api/internal/global"
	"server-api/internal/registry"
	"server-api/modules/demo/consumer"
	"server-api/modules/demo/internal/core"

	"github.com/gomooth/mq"
)

// Register 装配入口：登记面/任务/命令/消费者（由 modules/modules.go 清单调用）。
func Register() {

	// 消费者示例：redis 引擎声明（引擎由 [consumer].engine 决定，业务处理在面 consumer/）
	registry.RegisterConsumer(registry.Consumer{
		Engine: "redis",
		Topic:  core.TopicDemo,
		Handle: bridgeHandler(consumer.DemoHandler),
	})

	// NOTE: 新面登记加在此处之前
	// NOTE: 新任务登记加在此处之前
	// NOTE: 新命令登记加在此处之前
	// order.created 消费者：kafka 引擎，group order-recorder（业务处理在面 consumer/）
	registry.RegisterConsumer(registry.Consumer{
		Engine: "kafka",
		Topic:  core.TopicOrderCreated,
		Group:  "order-recorder",
		Handle: bridgeHandler(consumer.OrderCreatedHandler),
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
