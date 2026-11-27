// Package consumer example 模块消费者面包（薄：消息解析与分发，spec §8）：
// 只准 import internal/core；引擎无关的处理器声明在此。
package consumer

import (
	"context"
	"log/slog"

	"github.com/gomooth/pkg/mq"
)

// ExampleHandler example 消费者处理器（骨架；业务落 internal/core，此处保持薄分发）。
var ExampleHandler mq.IHandler = mq.FuncHandler(func(ctx context.Context, msg mq.Message) error {
	slog.InfoContext(ctx, "example consumer receive", "queue", msg.Queue, "data", string(msg.Data))
	return nil
})
