// Package consumer demo 模块消费者面（薄：引擎无关的处理器声明，
// spec §8）；topic 词汇表在 internal/core（消费与生产共享），
// 引擎构造统一走平台 engines.go 注册表。
package consumer

import (
	"context"
	"log/slog"

	"github.com/gomooth/mq"
)

// OrderCreatedHandler demo 消费者处理器（引擎无关声明：模块只声明 Handle，
// 引擎经登记处 Engine 字段声明、由 [consumer].engine 配置筛选接线）。
var OrderCreatedHandler mq.IHandler = mq.FuncHandler(func(ctx context.Context, msg mq.Message) error {
	slog.InfoContext(ctx, "demo consumer receive", "queue", msg.Queue, "data", string(msg.Data))
	return nil
})
