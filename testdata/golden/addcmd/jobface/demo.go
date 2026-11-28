// Package demo Demo 领域模块（spec §8）：模块资产私有，
// 其他模块仅可经 facade.go 的只读接口消费；装配入口由 modules/modules.go 清单调用。
package demo

import (
	"context"
	"log/slog"

	"server-api/internal/registry"
	"server-api/modules/demo/internal/core"

	fwmod "github.com/gomooth/framework/module"
)

// module 模块生命周期协议实现（私有；装配清单经 Module 消费其两个相位）。
type module struct{}

// Register 装配入口：登记面/任务/命令/消费者（由 modules/modules.go 清单调用）。
func (m *module) Register() {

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
	// demo:reload 一次性命令：-mode=cmd -cmd.name=demo:reload -cmd.args=key:value（业务入口在 internal/core）
	registry.RegisterCommand(registry.Command{
		Name: "demo:reload",
		Run: func(ctx context.Context, args map[string]string) error {
			slog.DebugContext(ctx, "demo:reload command", "args", args)
			return core.RunDemoReload(ctx, args)
		},
	})

	// NOTE: 新命令登记加在此处之前
	// NOTE: 新消费者登记加在此处之前

	registerMigration()
}

// Release 释放模块资源（当前无模块级资源）。
func (m *module) Release(ctx context.Context) error {
	return nil
}

// Module 模块生命周期实例（清单唯一消费；本行即编译期闭环点：缺任一方法编译失败）。
var Module fwmod.IModule = &module{}
