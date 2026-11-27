package example

// 对其他模块的只读服务契约（模块唯一对外出口，spec §8 红线）：
// 其他模块只准 import 本模块根包；本文件返回类型不得携带 gorm model。
// 本包当前无对外契约（模块间协作走 facade 同步调用 + 共享 DB，spec §9.12）。

// NOTE: 跨模块只读接口范本（按需实现，保持零业务状态）：
//
//	type ExampleBrief struct {
//		ID    int64
//		Title string
//	}
//
//	func ExampleBriefs(ctx context.Context, ids ...int64) ([]ExampleBrief, error) {
//		return core.ExampleBriefs(ctx, ids...)
//	}
