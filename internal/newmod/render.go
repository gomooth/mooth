package newmod

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/gomooth/mooth/internal/importfmt"
)

// templateFS 模板资产内嵌（随二进制分发——安装产物不依赖源码磁盘路径，
// module cache 清理后生成链不断）。
//
//go:embed templates/*.tmpl
var templateFS embed.FS

// faceInfo HTTP 面渲染信息（user/admin/openapi）。
type faceInfo struct {
	Dir       string // 面目录与包名（如 userapi）
	Port      string // registry 端口常量名（如 PortUser）
	PortName  string // facepath 端口名（admin/user/openapi——生成侧烘入字面量，端口归属是编译期事实）
	PortDesc  string // 端口描述（如 用户端）
	Service   string // 能力包目录与包名（如 user）
	GuardCall string // 受保护组 guard 工厂调用串（account facade 出口，模板生成 import + 组合）
}

// httpFaces 面名到渲染信息的映射（顺序即生成顺序）。
var httpFaces = map[Face]faceInfo{
	FaceUser:    {Dir: "userapi", Port: "PortUser", PortName: "user", PortDesc: "用户端", Service: "user", GuardCall: "account.Facade.UserGuard()"},
	FaceAdmin:   {Dir: "adminapi", Port: "PortAdmin", PortName: "admin", PortDesc: "管理端", Service: "admin", GuardCall: "account.Facade.AdminGuard()"},
	FaceOpenAPI: {Dir: "openapi", Port: "PortOpenAPI", PortName: "openapi", PortDesc: "三方开放面", Service: "openapi", GuardCall: "account.Facade.OpenapiAuth()"},
}

// GuardCall 面目录 → facade guard 调用串（单一权威：模板接线与 genapi 门禁
// 报错示例同源，防两处字符串漂移）。未知面返回空串
// （genapi 侧上游 faceDirs 白名单已拦，此处防御性）。
func GuardCall(faceDir string) string {
	for _, info := range httpFaces {
		if info.Dir == faceDir {
			return info.GuardCall
		}
	}
	return ""
}

// PortNameByFaceDir 面目录 → facepath 端口名（单一权威，与 GuardCall 同源：
// gen-api 门禁升级示例的可粘贴行须与模板生成形态一致）。
func PortNameByFaceDir(faceDir string) string {
	for _, info := range httpFaces {
		if info.Dir == faceDir {
			return info.PortName
		}
	}
	return ""
}

// renderCtx 模板渲染上下文（单一数据源，全部模板共用）。
type renderCtx struct {
	Name         string    // 模块名（demo）
	Title        string    // 首字母大写（Demo，标识符用）
	Seg          int       // ecode 模块序号（12）
	FirstCode    int       // 首个错误码（12001）
	FirstCodeStr string    // "12001"（langs 键）
	ModulePath   string    // import 前缀（server-api/modules/demo）
	Lang         string    // lang.json 渲染时设置（zh-CN / en-US；扩语言加 spec 即可，语言发现是动态的）
	CurFace      *faceInfo // 面模板（face_http/service）渲染时设置

	// TopicTitle/TopicName 词汇表骨架（topics.go.tmpl）随骨架落下的 topic 常量：
	// 常量名 Topic<TopicTitle>、值 <TopicName>。两者为空 = consumer 面渲染，落下
	// 以模块名命名的演示 topic（Topic<Title> = "<Name>"，模块装配文件登记消费者
	// 示例时引用它）；add-consumer/add-producer 新建词汇表时设为 --topic——增量
	// 命令的 topic 已有处理函数或发送函数引用，再带模块演示常量则无人引用。
	TopicTitle string
	TopicName  string

	HasJob      bool
	HasConsumer bool
	HTTPFaces   []faceInfo
}

// Render 渲染整棵 modules/<name>/ 子树（M3；add-face 复用单面渲染，Row 2 裁决）。
// 号段：EcodeStart=0 时自动扫描分配，显式指定时校验未被占用。
func Render(opts Options) error {
	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	if err := opts.Validate(); err != nil {
		return err
	}

	seg := opts.EcodeStart
	if seg == 0 {
		next, err := ScanEcodeRange(dir)
		if err != nil {
			return err
		}
		seg = next
	} else if err := CheckEcodeSegment(dir, seg); err != nil {
		return err
	}

	ctx := buildRenderCtx(opts, seg)

	// 恒定骨架：根包三件 + internal 子包 + langs + README
	files := []fileSpec{
		{tmpl: "module.go.tmpl", rel: "module.go"},
		{tmpl: "facade.go.tmpl", rel: "facade.go"},
		{tmpl: "migrate.go.tmpl", rel: "migrate.go"},
		{tmpl: "README.md.tmpl", rel: "README.md"},
		{tmpl: "module_test.go.tmpl", rel: "module_test.go"},
		{tmpl: "core.go.tmpl", rel: "internal/core/core.go"},
		{tmpl: "model.go.tmpl", rel: "internal/model/model.go"},
		{tmpl: "dao.go.tmpl", rel: "internal/dao/dao.go"},
		{tmpl: "cache.go.tmpl", rel: "internal/cache/cache.go"},
		{tmpl: "attr.go.tmpl", rel: "internal/attr/attr.go"},
		{tmpl: "filter.go.tmpl", rel: "internal/filter/filter.go"},
		{tmpl: "ecode.go.tmpl", rel: "internal/ecode/ecode.go"},
		{tmpl: "lang.json.tmpl", rel: "langs/zh-CN.json", lang: "zh-CN"},
		{tmpl: "lang.json.tmpl", rel: "langs/en-US.json", lang: "en-US"},
	}
	// 面增量（Row 2：单面渲染独立成 spec，add-face 复用）
	for _, spec := range faceSpecs(ctx) {
		files = append(files, spec)
	}

	root := filepath.Join(dir, opts.Name)
	for _, f := range files {
		if err := renderFile(ctx, f, root); err != nil {
			return err
		}
	}
	return nil
}

// fileSpec 单个渲染目标：模板名、模块根下相对路径、lang 与面参数（按需设置）。
type fileSpec struct {
	tmpl string
	rel  string
	lang string
	face *faceInfo // 面模板（face_http/service）渲染时设置

	// skipIfExists 目标文件已存在则跳过渲染（不覆盖）。
	// topics.go 专用：消息词汇表可能已含手写常量（B3-B6 的追加式生成依赖此守卫）。
	skipIfExists bool
}

// faceSpecs 按面生成渲染目标（Row 2：面渲染独立函数）。
// consumer 面产出两文件（B2 新形态，对齐模板仓 A1）：consumer/<name>.go
// 引擎无关处理器 + internal/core/topics.go 消息词汇表（已存在则跳过，不覆盖手写常量）。
func faceSpecs(ctx renderCtx) []fileSpec {
	var specs []fileSpec
	if ctx.HasConsumer {
		specs = append(specs,
			fileSpec{tmpl: "consumer_topic.go.tmpl", rel: "consumer/" + ctx.Name + ".go"},
			fileSpec{tmpl: "topics.go.tmpl", rel: "internal/core/topics.go", skipIfExists: true},
		)
	}
	for _, f := range ctx.HTTPFaces {
		specs = append(specs,
			fileSpec{tmpl: "face_http.go.tmpl", rel: f.Dir + "/main.go", face: &f},
			fileSpec{tmpl: "service.go.tmpl", rel: "internal/service/" + f.Service + "/service.go", face: &f},
		)
	}
	return specs
}

// buildRenderCtx 组装渲染上下文。
func buildRenderCtx(opts Options, seg int) renderCtx {
	ctx := renderCtx{
		Name:        opts.Name,
		Title:       toTitle(opts.Name),
		Seg:         seg,
		FirstCode:   seg*1000 + 1, // 模块码 = 模块序号×1000+序号位（五位 10001-99999）
		ModulePath:  "server-api/modules/" + opts.Name,
		HasJob:      hasFace(opts.Faces, FaceJob),
		HasConsumer: hasFace(opts.Faces, FaceConsumer),
		HTTPFaces:   nil,
	}
	ctx.FirstCodeStr = fmt.Sprintf("%d", ctx.FirstCode)
	for _, f := range opts.Faces {
		if info, ok := httpFaces[f]; ok {
			ctx.HTTPFaces = append(ctx.HTTPFaces, info)
		}
	}
	return ctx
}

// renderFile 渲染单个模板并落盘（Go 文件做 gofmt）。
func renderFile(ctx renderCtx, f fileSpec, moduleRoot string) error {
	target := filepath.Join(moduleRoot, f.rel)
	if f.skipIfExists {
		if _, err := os.Stat(target); err == nil {
			return nil // 已存在（可能含手写 topic 常量）不覆盖
		}
	}
	content, err := templateFS.ReadFile("templates/" + f.tmpl)
	if err != nil {
		return fmt.Errorf("读模板 %s 失败: %w", f.tmpl, err)
	}

	tpl, err := template.New(f.tmpl).Parse(string(content))
	if err != nil {
		return fmt.Errorf("解析模板 %s 失败: %w", f.tmpl, err)
	}

	if f.lang != "" {
		ctx.Lang = f.lang
	}
	if f.face != nil {
		ctx.CurFace = f.face
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, ctx); err != nil {
		return fmt.Errorf("渲染模板 %s 失败: %w", f.tmpl, err)
	}

	out := buf.Bytes()
	if strings.HasSuffix(f.rel, ".go") {
		formatted, err := importfmt.Format(target, out)
		if err != nil {
			return fmt.Errorf("模板 %s 产出非法 Go 代码: %w\n--- 产出 ---\n%s", f.tmpl, err, out)
		}
		out = formatted
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("创建目录 %s 失败: %w", filepath.Dir(target), err)
	}
	if err := os.WriteFile(target, out, 0o644); err != nil {
		return fmt.Errorf("写文件 %s 失败: %w", target, err)
	}
	return nil
}

// toTitle 首字母大写（标识符用，其余保持原样）。
func toTitle(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// hasFace 面集合包含判断。
func hasFace(faces []Face, f Face) bool {
	for _, x := range faces {
		if x == f {
			return true
		}
	}
	return false
}
