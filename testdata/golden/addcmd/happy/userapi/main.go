// Package userapi demo 模块用户端面（薄：controller 与路由挂载，spec §8）。
// 只准 import internal/service/user（+ core 只读）；请求/响应 DTO 与格式校验在本包。
package userapi

import "github.com/gin-gonic/gin"

// Register 挂载 demo 模块用户端路由（由端口运行器调用）。
func Register(router *gin.Engine) {
	// 模块存活探针（后续路由分组在此注册；JWT/角色中间件由端口策略组合）
	router.GET("/demo/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"module": "demo", "face": "userapi"})
	})

	// NOTE: 受保护路由分组在此注册（能力差异走 internal/service/user）
	// g := router.Group("/demo", ...middleware)
	// registerXxx(g)
}
