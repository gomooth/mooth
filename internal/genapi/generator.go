package genapi

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"

	"github.com/gomooth/mooth/internal/importfmt"
)

// APIInfo 包含API创建所需的所有信息
type APIInfo struct {
	Port         string          // 面端口：user / admin / openapi
	Module       string          // 模块树名（modules/<m>，mooth new-module 创建）
	Domain       string          // 业务域（modules/<m>/<face>/<domain>/；空 = 与 Module 同名）
	Description  string          // 域中文描述
	Endpoints    map[string]bool // 支持的端点列表
	PluralModule string          // 域复数形式（路由路径，自动生成）
	ModuleTitle  string          // 域首字母大写（自动生成）
	FaceDir      string          // 面目录名（user→userapi 等，自动生成）
	Public       bool            // --public：显式公开（挂面壳公开组 public，模块命名空间下无 guard；缺省 false=挂受保护组 protected——fail-secure）
}

// faceDirs 面端口 → 面壳目录名映射。
var faceDirs = map[string]string{
	"user":    "userapi",
	"admin":   "adminapi",
	"openapi": "openapi",
}

// GenerateAPI 生成完整的API代码（新模块结构）：
// controller/router 落 modules/<m>/<face>/<domain>/（域目录），
// service/request/response 落 modules/<m>/internal/service/<face>/<domain>/（能力包），
// route 分组文件落 modules/<m>/<face>/<domain>.go（package <face>）。
func GenerateAPI(info APIInfo) error {
	// 衍生字段
	if info.Domain == "" {
		info.Domain = info.Module
	}
	// domain 与 module 同为标识符来源（包名/函数名/目录名），同规则校验（C4）
	if err := validateIdentifier("domain", info.Domain); err != nil {
		return err
	}
	if err := validateIdentifier("module", info.Module); err != nil {
		return err
	}
	info.PluralModule = toPlural(info.Domain)
	info.ModuleTitle = toTitle(info.Domain)
	faceDir, ok := faceDirs[info.Port]
	if !ok {
		return fmt.Errorf("无效的端口 %q，合法值: user, admin, openapi", info.Port)
	}
	info.FaceDir = faceDir

	fmt.Printf("开始生成API: %s/%s/%s\n", info.Module, faceDir, info.Domain)
	fmt.Printf("域描述: %s\n", info.Description)
	fmt.Printf("复数形式: %s\n", info.PluralModule)
	fmt.Printf("支持的端点: %v\n", getEndpointNames(info.Endpoints))

	// 获取当前工作目录作为项目根目录
	projectRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("获取工作目录失败: %v", err)
	}

	// 目标模块树必须已存在（I3：typo 静默生成孤儿树——无 Register、不进清单、不可编译）
	if _, err := os.Stat(filepath.Join(projectRoot, "modules", info.Module)); err != nil {
		return fmt.Errorf("模块 %s 不存在于 modules/ 下（先用 mooth new-module %s 创建）", info.Module, info.Module)
	}

	// 面壳存在性校验（A2：模块无该面时先 add-face——校验先于任何目录创建，
	// 报错后零残留；现状缺口：此前 MkdirAll 会静默创建孤儿面目录）
	shellPath := filepath.Join(projectRoot, "modules", info.Module, faceDir, "main.go")
	if _, err := os.Stat(shellPath); err != nil {
		return fmt.Errorf("模块 %s 无 %s 面壳（modules/%s/%s/main.go 不存在），先用 mooth add-face %s --face %s", info.Module, faceDir, info.Module, faceDir, info.Module, info.Port)
	}

	// 目录路径（新模块结构）
	apiDir := filepath.Join(projectRoot, "modules", info.Module, faceDir, info.Domain)
	svcDir := filepath.Join(projectRoot, "modules", info.Module, "internal", "service", info.Port, info.Domain)

	// 检查目录是否存在，如果存在则警告
	if _, err := os.Stat(apiDir); !os.IsNotExist(err) {
		fmt.Printf("警告: 域目录已存在: %s\n", relativePath(apiDir))
		fmt.Println("将覆盖现有文件...")
	} else {
		if err := os.MkdirAll(apiDir, 0755); err != nil {
			return fmt.Errorf("创建域目录失败: %v", err)
		}
		fmt.Printf("创建域目录: %s\n", relativePath(apiDir))
	}
	if err := os.MkdirAll(svcDir, 0755); err != nil {
		return fmt.Errorf("创建能力包目录失败: %v", err)
	}
	fmt.Printf("能力包目录: %s\n", relativePath(svcDir))

	// 生成控制器文件（域目录）
	controllerContent, err := generateController(info)
	if err != nil {
		return fmt.Errorf("生成控制器失败: %v", err)
	}
	controllerPath := filepath.Join(apiDir, "controller.go")
	if err := generateFile(controllerPath, controllerContent); err != nil {
		return err
	}
	fmt.Printf("生成控制器文件: %s\n", relativePath(controllerPath))

	// 生成服务层文件（能力包）
	serviceContent, err := generateService(info)
	if err != nil {
		return fmt.Errorf("生成服务层失败: %v", err)
	}
	servicePath := filepath.Join(svcDir, "service.go")
	if err := generateFile(servicePath, serviceContent); err != nil {
		return err
	}
	fmt.Printf("生成服务层文件: %s\n", relativePath(servicePath))

	// 生成请求结构文件（能力包）
	requestContent, err := generateRequest(info)
	if err != nil {
		return fmt.Errorf("生成请求结构失败: %v", err)
	}
	requestPath := filepath.Join(svcDir, "request.go")
	if err := generateFile(requestPath, requestContent); err != nil {
		return err
	}
	fmt.Printf("生成请求结构文件: %s\n", relativePath(requestPath))

	// 生成响应结构文件（能力包）
	responseContent, err := generateResponse(info)
	if err != nil {
		return fmt.Errorf("生成响应结构失败: %v", err)
	}
	responsePath := filepath.Join(svcDir, "response.go")
	if err := generateFile(responsePath, responseContent); err != nil {
		return err
	}
	fmt.Printf("生成响应结构文件: %s\n", relativePath(responsePath))

	// 生成路由分组文件（域包，package <domain>，导出 Register）
	routeContent, err := generateRoute(info)
	if err != nil {
		return fmt.Errorf("生成路由文件失败: %v", err)
	}
	routePath := filepath.Join(apiDir, "router.go")
	if err := generateFile(routePath, routeContent); err != nil {
		return err
	}
	fmt.Printf("生成路由文件: %s\n", relativePath(routePath))

	//ecode/langs 联动（域五文件落盘后、面壳挂载前）——域 NotFound 码
	// 与词条自动登记，产物即教程；幂等（同域重跑零重复追加）
	code, err := appendDomainEcode(projectRoot, info.Module, info.ModuleTitle)
	if err != nil {
		return err
	}
	if err := insertLangEntries(projectRoot, info.Module, code); err != nil {
		return err
	}

	// A2：面壳自动挂载（幂等；锚缺失/同包名冲突报错指路，产物不回滚；
	//默认挂受保护组 protected，--public 显式公开；V4 形态面壳触发升级门禁）
	if err := mountDomain(projectRoot, info.Module, faceDir, info.Domain, info.Public); err != nil {
		return err
	}

	fmt.Println("✅ API代码生成完成！")

	return nil
}

// validateIdentifier 标识符校验（包名/目录名/函数名来源）：
// 非空、小写字母数字、字母开头、非保留包名（与 newmod.validateName 同规则）。
func validateIdentifier(field, name string) error {
	if name == "" {
		return fmt.Errorf("%s 不能为空", field)
	}
	if name == "main" {
		return fmt.Errorf("%s %q 是保留包名", field, name)
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return fmt.Errorf("%s %q 不能以数字开头（将作为包名）", field, name)
			}
		default:
			return fmt.Errorf("%s %q 只能包含小写字母数字", field, name)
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

// generateFile 生成文件（A1：落盘前 gofmt 规范化，产物即 make fmt 等价形态；
// 模板渲染语法破坏即校验拒写——报错带文件名，不落盘）
func generateFile(filePath, content string) error {
	// 确保目录存在
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建目录失败: %v", err)
	}

	formatted, err := importfmt.Format(filePath, []byte(content))
	if err != nil {
		return fmt.Errorf("格式化 %s 失败（模板渲染产物语法破坏，不落盘）: %w", filePath, err)
	}

	// 写入文件
	if err := os.WriteFile(filePath, formatted, 0644); err != nil {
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
