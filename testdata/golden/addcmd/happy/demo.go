// Package demo Demo 领域模块（spec §8）：模块资产私有，
// 其他模块仅可经 facade.go 的只读接口消费；装配入口由 modules/modules.go 清单调用。
package demo

import (
	"context"

	"log/slog"
	"server-api/internal/global"
	"server-api/internal/registry"
	"server-api/modules/demo/internal/core"
	"server-api/modules/demo/userapi"
)

// Register 装配入口：登记面/任务/命令/消费者（由 modules/modules.go 清单调用）。
func Register() {

	// 用户端：挂载 demo 模块路由
	registry.RegisterRoutes(registry.PortUser, userapi.Register)

	// NOTE: 新面登记加在此处之前
	// NOTE: 新任务登记加在此处之前
	// demo-simple 一次性命令：-mode=cmd -cmd.name=demo-simple -cmd.args=key:value（业务入口在 internal/core）
	registry.RegisterCommand(registry.Command{
		Name: "demo-simple",
		Run: func(ctx context.Context, args map[string]string) error {
			slog.DebugContext(ctx, "demo-simple command", "args", args)
			return core.RunDemoSimple(ctx, args)
		},
	})

	// NOTE: 新命令登记加在此处之前
	// NOTE: 新消费者登记加在此处之前

	registerMigration()

	// 模块资源释放挂进 global 释放链（LIFO）
	global.RegisterRelease(func(_ context.Context) error { return Release() })
}

// Release 释放模块资源（当前无模块级资源）。
func Release() error {
	return nil
}
