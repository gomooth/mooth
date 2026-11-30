// 纯单测范本：零 setup、不读配置、不碰 storage（三档测试约定，范本见模板仓
// modules/example）。write-once 语义：add-face/add-consumer 不回写本文件，
// 克隆者在此文件上手写扩展。
package demo_test

import (
	"testing"

	"server-api/internal/registry"

	"server-api/modules"
	"server-api/modules/demo"

	"github.com/stretchr/testify/assert"
)

// TestModuleRegisteredViaManifest 验证清单装配链路：RegisterAll 重复调用
// 不 panic（会向全局 registry 追加重复登记——真实进程仅调用一次，此处仅
// 验证装配不炸）、
// Facade 单例就位、消费者登记可见。
func TestModuleRegisteredViaManifest(t *testing.T) {
	modules.RegisterAll()
	modules.RegisterAll() // 重复登记不 panic（幂等性不成立，语义见上注）

	assert.NotNil(t, demo.Facade)

	// consumer 面登记项可见（topic 值即模块名，见 internal/core/topics.go）
	demo.Module.Register()
	found := false
	for _, c := range registry.Consumers() {
		if c.Engine == "redis" && c.Topic == "demo" {
			found = true
		}
	}
	assert.True(t, found, "demo 应登记 redis 消费者（topic=demo）")
}
