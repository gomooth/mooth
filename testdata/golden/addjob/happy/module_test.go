// 纯单测范本：零 setup、不读配置、不碰 storage（三档测试约定，范本见模板仓
// modules/example）。write-once 语义：add-face/add-consumer 不回写本文件，
// 克隆者在此文件上手写扩展。
package demo_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"server-api/modules"
	"server-api/modules/demo"
)

// TestModuleRegisteredViaManifest 验证清单装配链路：RegisterAll 重复调用
// 不 panic（同名任务/消费者登记幂等追加、命令重名 warn 跳过——registry
// 现语义），
// Facade 单例就位。
func TestModuleRegisteredViaManifest(t *testing.T) {
	modules.RegisterAll()
	modules.RegisterAll() // 重复登记不 panic（幂等语义见上注）

	assert.NotNil(t, demo.Facade)
}
