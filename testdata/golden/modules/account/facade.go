// Package account 脱敏最小样例（源自模板仓 modules/account 的 facade.go 与 account.go）：
// 仅保留 V4 模块生命周期形态（module/Module var）与跨模块只读 facade 形态，
// 供 mooth 清单重生成测试扫描。真实实现见模板仓 modules/account。
package account

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

// module 模块生命周期协议实现（私有；装配清单经 Module 消费其两个相位）。
type module struct{}

// Register 装配入口（真实实现登记 migrate/seed/三面挂载，见模板仓 modules/account/account.go）。
func (m *module) Register() {}

// Release 释放模块资源（脱敏样例：无模块级资源）。
func (m *module) Release(ctx context.Context) error {
	return nil
}

// Module 模块生命周期实例（清单唯一消费；本行即编译期闭环点：缺任一方法编译失败）。
var Module fwmod.IModule = &module{}

// IFacade 跨模块只读契约（模块唯一对外出口，spec §8 红线：model 不跨模块）。
type IFacade interface {
	fwmod.IFacade // 家族封印基座（spec §3.4）

	// NOTE: 新增跨模块只读出口加在此处之前
	UserBriefs(ctx context.Context, ids ...int64) ([]UserBrief, error)
	HasAnyRole(ctx context.Context, userID int64, roles ...string) (bool, error)
	RoleName(genre uint8) string
}

// Facade 模块唯一对外能力入口（零业务状态；测试替身唯一可换点，仅测试可赋值）。
var Facade IFacade = &facade{}

// facade 私有实现（嵌入家族基座；返回类型不得携带 gorm model）。
type facade struct{ fwmod.Facade }

// UserBrief 用户简要信息（跨模块只读消费的唯一形态，spec §8 红线：model 不跨模块）。
type UserBrief struct {
	ID       int64
	Nickname string
	Roles    []string
}

// UserBriefs 按 ID 批量取用户简要信息（脱敏样例：签名与模板仓 facade.go 保持一致）。
func (f *facade) UserBriefs(ctx context.Context, ids ...int64) ([]UserBrief, error) {
	return nil, nil
}

// HasAnyRole 判断用户是否持有任一角色（脱敏样例：签名与模板仓 facade.go 保持一致）。
func (f *facade) HasAnyRole(ctx context.Context, userID int64, roles ...string) (bool, error) {
	return false, nil
}

// RoleName 角色字符串（脱敏样例：签名与模板仓 facade.go 保持一致）。
func (f *facade) RoleName(genre uint8) string {
	return "user"
}
