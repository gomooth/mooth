package apigen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"
)

// APIInfo 包含API创建所需的所有信息
type APIInfo struct {
	Port         string          // "admin" 或 "user"
	Module       string          // 模块名称（小写，单数形式）
	Description  string          // 模块中文描述
	Endpoints    map[string]bool // 支持的端点列表
	PluralModule string          // 模块复数形式（自动生成）
	ModuleTitle  string          // 首字母大写的模块名
}

// GenerateAPI 生成完整的API代码
func GenerateAPI(info APIInfo) error {
	// 设置衍生字段
	info.PluralModule = toPlural(info.Module)
	info.ModuleTitle = toTitle(info.Module)

	fmt.Printf("开始生成API: %s/%s\n", info.Port, info.Module)
	fmt.Printf("模块描述: %s\n", info.Description)
	fmt.Printf("复数形式: %s\n", info.PluralModule)
	fmt.Printf("支持的端点: %v\n", getEndpointNames(info.Endpoints))

	// 获取当前工作目录作为项目根目录
	projectRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("获取工作目录失败: %v", err)
	}

	// API目录路径
	apiDir := filepath.Join(projectRoot, "internal", "app", "http", "internal", "api", info.Port, info.Module)
	routeDir := filepath.Join(projectRoot, "internal", "app", "http", "internal", "route", info.Port)

	// 检查目录是否存在，如果存在则警告
	if _, err := os.Stat(apiDir); !os.IsNotExist(err) {
		fmt.Printf("警告: API目录已存在: %s\n", relativePath(apiDir))
		fmt.Println("将覆盖现有文件...")
	} else {
		// 创建API目录
		if err := os.MkdirAll(apiDir, 0755); err != nil {
			return fmt.Errorf("创建API目录失败: %v", err)
		}
		fmt.Printf("创建API目录: %s\n", relativePath(apiDir))
	}

	// 创建路由目录（如果需要）
	if info.Port != "auth" && info.Port != "file" && info.Port != "ping" {
		if err := os.MkdirAll(routeDir, 0755); err != nil {
			return fmt.Errorf("创建路由目录失败: %v", err)
		}
		fmt.Printf("创建路由目录: %s\n", relativePath(routeDir))
	}

	// 生成控制器文件
	controllerContent, err := generateController(info)
	if err != nil {
		return fmt.Errorf("生成控制器失败: %v", err)
	}
	controllerPath := filepath.Join(apiDir, "controller.go")
	if err := generateFile(controllerPath, controllerContent); err != nil {
		return err
	}
	fmt.Printf("生成控制器文件: %s\n", relativePath(controllerPath))

	// 生成服务层文件
	serviceContent, err := generateService(info)
	if err != nil {
		return fmt.Errorf("生成服务层失败: %v", err)
	}
	servicePath := filepath.Join(apiDir, "service.go")
	if err := generateFile(servicePath, serviceContent); err != nil {
		return err
	}
	fmt.Printf("生成服务层文件: %s\n", relativePath(servicePath))

	// 生成请求结构文件
	requestContent, err := generateRequest(info)
	if err != nil {
		return fmt.Errorf("生成请求结构失败: %v", err)
	}
	requestPath := filepath.Join(apiDir, "request.go")
	if err := generateFile(requestPath, requestContent); err != nil {
		return err
	}
	fmt.Printf("生成请求结构文件: %s\n", relativePath(requestPath))

	// 生成响应结构文件
	responseContent, err := generateResponse(info)
	if err != nil {
		return fmt.Errorf("生成响应结构失败: %v", err)
	}
	responsePath := filepath.Join(apiDir, "response.go")
	if err := generateFile(responsePath, responseContent); err != nil {
		return err
	}
	fmt.Printf("生成响应结构文件: %s\n", relativePath(responsePath))

	// 生成路由文件（如果不是公共端口）
	if info.Port != "auth" && info.Port != "file" && info.Port != "ping" {
		routeContent, err := generateRoute(info)
		if err != nil {
			return fmt.Errorf("生成路由文件失败: %v", err)
		}
		routePath := filepath.Join(routeDir, info.Module+".go")
		if err := generateFile(routePath, routeContent); err != nil {
			return err
		}
		fmt.Printf("生成路由文件: %s\n", relativePath(routePath))
	}

	fmt.Println("✅ API代码生成完成！")

	// 集成路由到主路由文件
	if info.Port != "auth" && info.Port != "file" && info.Port != "ping" {
		if err := integrateRoutes(info.Port, info.Module); err != nil {
			return fmt.Errorf("路由集成失败: %v", err)
		}
	}

	return nil
}

// toPlural 将单数名词转换为复数形式
func toPlural(singular string) string {
	// 简单复数化规则
	if strings.HasSuffix(singular, "y") {
		return strings.TrimSuffix(singular, "y") + "ies"
	} else if strings.HasSuffix(singular, "s") ||
		strings.HasSuffix(singular, "x") ||
		strings.HasSuffix(singular, "z") ||
		strings.HasSuffix(singular, "ch") ||
		strings.HasSuffix(singular, "sh") {
		return singular + "es"
	} else {
		return singular + "s"
	}
}

// toTitle 将字符串首字母大写
func toTitle(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// toTitleCase 将字符串转换为标题格式（替代strings.Title）
func toTitleCase(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// getEndpointNames 获取端点名称列表
func getEndpointNames(endpoints map[string]bool) []string {
	var names []string
	for endpoint, enabled := range endpoints {
		if enabled {
			names = append(names, endpoint)
		}
	}
	return names
}

// relativePath 返回相对于当前工作目录的路径
func relativePath(fullPath string) string {
	wd, err := os.Getwd()
	if err != nil {
		// 如果获取当前目录失败，返回原路径
		return fullPath
	}

	relPath, err := filepath.Rel(wd, fullPath)
	if err != nil {
		// 如果计算相对路径失败，返回原路径
		return fullPath
	}

	return relPath
}

// generateFile 生成文件
func generateFile(filePath, content string) error {
	// 确保目录存在
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建目录失败: %v", err)
	}

	// 写入文件
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		return fmt.Errorf("写入文件失败: %v", err)
	}

	return nil
}

// renderTemplate 渲染模板
func renderTemplate(tmplStr string, data APIInfo) (string, error) {
	tmpl, err := template.New("").Parse(tmplStr)
	if err != nil {
		return "", fmt.Errorf("解析模板失败: %v", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("渲染模板失败: %v", err)
	}
	return buf.String(), nil
}

// loadTemplate 从文件加载模板
func loadTemplate(templateName string) (string, error) {
	// 获取当前文件所在目录
	_, filename, _, _ := runtime.Caller(0)
	baseDir := filepath.Dir(filename)

	templatePath := filepath.Join(baseDir, "templates", templateName)

	content, err := os.ReadFile(templatePath)
	if err != nil {
		return "", fmt.Errorf("读取模板文件失败: %s: %v", templatePath, err)
	}

	return string(content), nil
}

// generateController 生成控制器模板
func generateController(info APIInfo) (string, error) {
	tmpl, err := loadTemplate("controller.go.tmpl")
	if err != nil {
		return "", err
	}
	return renderTemplate(tmpl, info)
}

// generateService 生成服务层模板
func generateService(info APIInfo) (string, error) {
	tmpl, err := loadTemplate("service.go.tmpl")
	if err != nil {
		return "", err
	}
	return renderTemplate(tmpl, info)
}

// generateRequest 生成请求结构模板
func generateRequest(info APIInfo) (string, error) {
	tmpl, err := loadTemplate("request.go.tmpl")
	if err != nil {
		return "", err
	}
	return renderTemplate(tmpl, info)
}

// generateResponse 生成响应结构模板
func generateResponse(info APIInfo) (string, error) {
	tmpl, err := loadTemplate("response.go.tmpl")
	if err != nil {
		return "", err
	}
	return renderTemplate(tmpl, info)
}

// generateRoute 生成路由模板
func generateRoute(info APIInfo) (string, error) {
	tmpl, err := loadTemplate("route.go.tmpl")
	if err != nil {
		return "", err
	}
	return renderTemplate(tmpl, info)
}

// integrateRoutes 集成路由到主路由文件
func integrateRoutes(port, module string) error {
	fmt.Printf("开始集成路由: %s/%s\n", port, module)

	// 获取项目根目录
	projectRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("获取项目根目录失败: %v", err)
	}

	// 1. 更新端口主路由文件
	if err := updatePortMainRoute(projectRoot, port, module); err != nil {
		return fmt.Errorf("更新端口主路由文件失败: %v", err)
	}

	// 2. 更新主路由文件（如果需要）
	if err := updateMainRoute(projectRoot, port); err != nil {
		return fmt.Errorf("更新主路由文件失败: %v", err)
	}

	fmt.Println("✅ 路由集成完成！")
	return nil
}

// updatePortMainRoute 更新端口的主路由文件
func updatePortMainRoute(projectRoot, port, module string) error {
	// 确定端口主路由文件路径
	var portMainRoutePath string
	switch port {
	case "admin":
		portMainRoutePath = filepath.Join(projectRoot, "internal", "app", "http", "internal", "route", port, "main.go")
	case "user":
		// 检查user端口主路由文件是否存在
		portMainRoutePath = filepath.Join(projectRoot, "internal", "app", "http", "internal", "route", port, "main.go")
		if _, err := os.Stat(portMainRoutePath); os.IsNotExist(err) {
			// 创建user端口主路由文件
			if err := createUserMainRoute(projectRoot); err != nil {
				return err
			}
		}
	default:
		// auth、file、ping端口不需要更新
		return nil
	}

	// 读取端口主路由文件
	content, err := os.ReadFile(portMainRoutePath)
	if err != nil {
		return fmt.Errorf("读取端口主路由文件失败: %v", err)
	}

	lines := strings.Split(string(content), "\n")

	// 查找registerUser调用位置
	registerCall := fmt.Sprintf("register%s(", toTitleCase(module))
	alreadyExists := false

	for _, line := range lines {
		if strings.Contains(line, registerCall) {
			alreadyExists = true
			break
		}
	}

	if alreadyExists {
		fmt.Printf("路由注册调用已存在: %s\n", registerCall)
		return nil
	}

	// 查找最后一个register调用
	lastRegisterIndex := -1
	for i, line := range lines {
		if strings.Contains(line, "register") && strings.Contains(line, "(") {
			lastRegisterIndex = i
		}
	}

	if lastRegisterIndex == -1 {
		// 如果没有找到register调用，在合适的位置添加
		for i, line := range lines {
			if strings.Contains(line, "func Register") {
				// 在函数结束前添加
				for j := i; j < len(lines); j++ {
					if strings.Contains(lines[j], "}") && strings.Count(lines[j], "{") == 0 {
						// 在函数结束前添加注册调用
						newLine := fmt.Sprintf("\tregister%s(ra)", toTitleCase(module))
						lines = append(lines[:j], append([]string{newLine}, lines[j:]...)...)
						break
					}
				}
				break
			}
		}
	} else {
		// 在最后一个register调用后添加新的注册调用
		newLine := fmt.Sprintf("\tregister%s(ra)", toTitleCase(module))
		lines = append(lines[:lastRegisterIndex+1], append([]string{newLine}, lines[lastRegisterIndex+1:]...)...)
	}

	// 写入文件
	newContent := strings.Join(lines, "\n")
	if err := os.WriteFile(portMainRoutePath, []byte(newContent), 0644); err != nil {
		return fmt.Errorf("写入端口主路由文件失败: %v", err)
	}

	fmt.Printf("更新端口主路由文件: %s\n", relativePath(portMainRoutePath))
	return nil
}

// createUserMainRoute 创建user端口主路由文件
func createUserMainRoute(projectRoot string) error {
	userRouteDir := filepath.Join(projectRoot, "internal", "app", "http", "internal", "route", "user")

	// 创建目录
	if err := os.MkdirAll(userRouteDir, 0755); err != nil {
		return fmt.Errorf("创建user路由目录失败: %v", err)
	}

	// 创建主路由文件内容
	content := `package user

import (
	"server-api/global"
	"server-api/internal/app/http/internal/helper"

	"github.com/gin-gonic/gin"

	"github.com/gomooth/pkg/http/jwt/jwtstore"
	"github.com/gomooth/pkg/http/middleware"
)

func Register(router *gin.Engine) {
	ra := router.Group(
		"/user",
		middleware.RESTFul(global.ApiVersionLatest),
		middleware.JWTStatefulWith(
			helper.JWTOption(false),
			jwtstore.NewMultiRedisStore(global.SessionStoreClient), // 多地登录
		),
		middleware.WithRole(global.RoleUser),
	)

	// NOTE: 注册user端路由模块
	// registerExample(ra)
}
`

	// 写入文件
	filePath := filepath.Join(userRouteDir, "main.go")
	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		return fmt.Errorf("创建user主路由文件失败: %v", err)
	}

	fmt.Printf("创建user端口主路由文件: %s\n", relativePath(filePath))
	return nil
}

// updateMainRoute 更新主路由文件
func updateMainRoute(projectRoot, port string) error {
	mainRoutePath := filepath.Join(projectRoot, "internal", "app", "http", "main.go")

	// 检查主路由文件是否存在，如果不存在则不需要更新
	if _, err := os.Stat(mainRoutePath); os.IsNotExist(err) {
		fmt.Printf("主路由文件不存在，跳过更新: %s\n", relativePath(mainRoutePath))
		return nil
	}

	// 读取主路由文件
	content, err := os.ReadFile(mainRoutePath)
	if err != nil {
		return fmt.Errorf("读取主路由文件失败: %v", err)
	}

	lines := strings.Split(string(content), "\n")

	// 检查是否需要添加user端口注册
	if port == "user" {
		// 检查是否已导入user包
		userImport := `"server-api/internal/app/http/internal/route/user"`
		hasUserImport := false

		for _, line := range lines {
			if strings.Contains(line, userImport) {
				hasUserImport = true
				break
			}
		}

		if !hasUserImport {
			// 在admin导入后添加user导入
			for i, line := range lines {
				if strings.Contains(line, `"server-api/internal/app/http/internal/route/admin"`) {
					// 在下一行添加user导入
					newLine := fmt.Sprintf("\t%s", userImport)
					lines = append(lines[:i+1], append([]string{newLine}, lines[i+1:]...)...)
					break
				}
			}
		}

		// 检查是否已调用user.Register
		userRegisterCall := "user.Register(router)"
		hasUserRegister := false

		for _, line := range lines {
			if strings.Contains(line, userRegisterCall) {
				hasUserRegister = true
				break
			}
		}

		if !hasUserRegister {
			// 在admin.Register调用后添加user.Register调用
			for i, line := range lines {
				if strings.Contains(line, "admin.Register(router)") {
					// 在下一行添加user.Register调用
					newLine := fmt.Sprintf("\t%s", userRegisterCall)
					lines = append(lines[:i+1], append([]string{newLine}, lines[i+1:]...)...)
					break
				}
			}
		}
	}

	// 写入文件
	newContent := strings.Join(lines, "\n")
	if err := os.WriteFile(mainRoutePath, []byte(newContent), 0644); err != nil {
		return fmt.Errorf("写入主路由文件失败: %v", err)
	}

	fmt.Printf("更新主路由文件: %s\n", relativePath(mainRoutePath))
	return nil
}
