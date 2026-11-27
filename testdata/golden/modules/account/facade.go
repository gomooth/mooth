// Package account 脱敏最小样例（源自模板仓 modules/account 的 facade.go 与 account.go）：
// 仅保留跨模块只读 facade 形态与 Register 装配入口，供 mooth 清单重生成测试扫描。
// 真实实现见模板仓 modules/account。
package account

// Register 装配入口（真实实现登记 migrate/seed/三面挂载，见模板仓 modules/account/account.go）。
func Register() {}

// UserBrief 用户简要信息（跨模块只读消费的唯一形态，spec §8 红线：model 不跨模块）。
type UserBrief struct {
	ID       int64
	Nickname string
	Roles    []string
}

// UserBriefs 按 ID 批量取用户简要信息（脱敏样例：签名与模板仓 facade.go 保持一致）。
func UserBriefs(ids ...int64) ([]UserBrief, error) {
	return nil, nil
}
