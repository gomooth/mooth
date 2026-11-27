// Package core demo 模块消息词汇表与生产范本落点（spec §5.3 依赖方向）：
// consumer 是面，topic 常量与发送函数落 core（业务包不依赖面），
// 消费与生产共享同一词汇表。
package core

// TopicDemo demo 消费者演示 topic（模块消息词汇表：消费与生产共享）。

const TopicDemo = "demo"

// TopicOrderCreated order.created topic（模块消息词汇表：消费与生产共享）。

const TopicOrderCreated = "order.created"

// NOTE: 新 topic 常量加在此处之前
