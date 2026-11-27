// Package core demo 模块生产者发送函数（spec §5.3 依赖方向）：发送函数落
// core（业务包不依赖面），经平台 mqhelper 懒构造生产者——引擎由 [producer] 配置
// 决定，模块零引擎 wiring（引擎构造统一走平台 engines.go 注册表）。
package core

import (
	"context"

	"server-api/internal/mqhelper"

	"github.com/gomooth/xerror"
)

// PublishDemoEvents demo.events topic 发送函数（core 薄发送）：经平台生产者
// （mqhelper 懒构造单例）向 TopicDemoEvents 发一条消息，xerror.Wrap 错误包装；
// 调用方容错处理——生产失败不阻断业务。
func PublishDemoEvents(ctx context.Context, data []byte) error {
	producer, err := mqhelper.GetProducer()
	if err != nil {
		return xerror.Wrap(err, "demo publish demo.events: get producer failed")
	}
	return xerror.Wrap(producer.Produce(ctx, TopicDemoEvents, data), "demo publish demo.events: produce failed")
}

// NOTE: 新发送函数加在此处之前
