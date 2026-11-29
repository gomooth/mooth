// Package userapi demo 模块用户端面（薄：controller 与路由挂载，spec §8）。
// 只准 import internal/service/user（+ core 只读）；请求/响应 DTO 与格式校验在本包。
package userapi

import (
	"server-api/modules/account"

	"github.com/gin-gonic/gin"
)

// Register 挂载 demo 模块用户端路由（由端口运行器调用）。
func Register(router *gin.Engine) {
	// 模块存活探针（公开）
	router.GET("/demo/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"module": "demo", "face": "userapi"})
	})

	// 受保护组（面壳建现成组，业务域收组不自建；认证域例外：公开+受保护两组域内自建）
	protected := router.Group("/demo", account.Facade.UserGuard()...)
	// 空组占位引用（首个 gen-api 挂载前 protected 未被使用会编译红；挂载后此行冗余但合法，可删）
	_ = protected

	// NOTE: 域 Register 在此组合（受保护域收 protected；公开域收 router）
	// product.Register(protected)
}
