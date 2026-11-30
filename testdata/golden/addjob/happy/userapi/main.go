// Package userapi demo 模块用户端面（薄：controller 与路由挂载）。
// 只准 import internal/service/user（+ core 只读）；请求/响应 DTO 与格式校验在本包。
package userapi

import (
	"server-api/modules/account"
	"server-api/shared/facepath"

	"github.com/gin-gonic/gin"
)

// Register 挂载 demo 模块用户端路由（由端口运行器调用）。
func Register(router *gin.Engine) {
	// 模块存活探针（公开；前缀经 facepath——端口隔离模式运行时决定）
	router.GET(facepath.Prefix("user", "demo")+"/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"module": "demo", "face": "userapi"})
	})

	// 公开组（同模块命名空间、无 guard——真无鉴权端点收组；gen-api --public 域挂这里）
	public := router.Group(facepath.Prefix("user", "demo"))
	// 受保护组（面壳建现成组，业务域收组不自建；认证域例外：公开+受保护两组域内自建）
	protected := router.Group(facepath.Prefix("user", "demo"), account.Facade.UserGuard()...)
	// 空组占位引用（首个 gen-api 挂载前 public/protected 未被使用会编译红；挂载后冗余但合法，可删）
	_ = public
	_ = protected

	// NOTE: 域 Register 在此组合（受保护域收 protected；公开域收 public；认证域域内自建）
	// product.Register(protected)
}
