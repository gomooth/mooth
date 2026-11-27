package newmod

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
)

// noteAnchor Register 内的补面锚点（module.go.tmpl 生成；新面登记插在锚之前）。
const noteAnchor = "// NOTE: 新面/新任务的登记加在此处之前"

// AddFaceOptions add-face 命令参数。
type AddFaceOptions struct {
	Module     string // 目标模块名（须已存在）
	Face       Face   // 补的面（单面）
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddFace 给既有模块补面（M5）：渲染该面的文件（面包 + 能力包，复用 M3 面渲染），
// 在模块根 <name>.go 的 Register 内按 NOTE 锚点追加登记（既有手改内容不重排），
// 同步重生成模块清单。模块不存在 / 面已存在 / 非法面名 → error。
func AddFace(opts AddFaceOptions) error {
	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	if !validFaces[opts.Face] {
		return fmt.Errorf("非法面名 %q，合法值: %s", opts.Face, joinFaces())
	}

	root := filepath.Join(dir, opts.Module)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）", opts.Module, root)
	}
	if err := checkFaceAbsent(root, opts.Module, opts.Face); err != nil {
		return err
	}
	// job 面的登记引用 internal/core（RunX 委托）；非 mooth 生成的模块无此包
	if opts.Face == FaceJob {
		if _, err := os.Stat(filepath.Join(root, "internal", "core")); err != nil {
			return fmt.Errorf("模块 %s 缺少 internal/core 包（job 面登记委托 core.Run%s；模块须由 mooth new-module 创建）", opts.Module, toTitle(opts.Module))
		}
	}

	// 1. 渲染面文件（复用 M3 面渲染：faceSpecs 只含新面）
	ctx := renderCtx{
		Name:        opts.Module,
		Title:       toTitle(opts.Module),
		HasJob:      opts.Face == FaceJob,
		HasConsumer: opts.Face == FaceConsumer,
		HTTPFaces:   nil,
	}
	if info, ok := httpFaces[opts.Face]; ok {
		ctx.HTTPFaces = []faceInfo{info}
	}
	for _, f := range faceSpecs(ctx) {
		if err := renderFile(ctx, f, root); err != nil {
			return err
		}
	}

	// 2. 模块根 Register 追加登记（import + 登记块 + consumer 的 bridgeHandler）
	if err := patchModuleRegister(root, ctx, opts.Face); err != nil {
		return err
	}

	// 3. 同步重生成清单（幂等：模块已在清单，重复登记被重写归一）
	return RegenManifest(dir)
}

// checkFaceAbsent 面冲突检测：HTTP/consumer 面看目录，job 面看 Register 登记痕迹。
func checkFaceAbsent(root, name string, face Face) error {
	switch face {
	case FaceJob:
		module := filepath.Join(root, name+".go")
		data, err := os.ReadFile(module)
		if err != nil {
			return fmt.Errorf("读模块装配文件失败: %w", err)
		}
		if strings.Contains(string(data), "registry.RegisterJob(") {
			return fmt.Errorf("模块 %s 的 job 面已存在（Register 内已有任务登记）", name)
		}
	default:
		faceDir := faceDirName(face)
		if _, err := os.Stat(filepath.Join(root, faceDir)); err == nil {
			return fmt.Errorf("模块 %s 的 %s 面已存在（目录 %s/ 不为空，不覆盖；如需调整请手工编辑）", name, face, faceDir)
		}
	}
	return nil
}

// faceDirName 面目录名。
func faceDirName(face Face) string {
	if info, ok := httpFaces[face]; ok {
		return info.Dir
	}
	return string(face)
}

// patchModuleRegister 在模块根 <name>.go 追加面登记：import 块尾插 import、
// NOTE 锚前（锚缺失则 Register 函数体首）插登记块；consumer 面补 bridgeHandler。
// 改写后经 gofmt 校验（语法破坏即报错，不落盘）。
func patchModuleRegister(root string, ctx renderCtx, face Face) error {
	path := filepath.Join(root, ctx.Name+".go")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读模块装配文件失败: %w", err)
	}
	src := string(data)

	imports := faceImports(ctx, face)
	for _, imp := range imports {
		if hasImportLine(src, imp) {
			continue
		}
		src, err = appendImport(src, imp)
		if err != nil {
			return err
		}
	}

	block := faceRegisterBlock(ctx, face)
	if block != "" && !strings.Contains(src, blockRegisterMark(face, ctx)) {
		src, err = insertRegisterBlock(src, block)
		if err != nil {
			return err
		}
	}

	if face == FaceConsumer && !strings.Contains(src, "func bridgeHandler(") {
		src += "\n" + bridgeHandlerSrc
	}

	formatted, err := format.Source([]byte(src))
	if err != nil {
		return fmt.Errorf("补面后模块装配文件语法非法（拒绝落盘）: %w\n--- 改写后 ---\n%s", err, src)
	}
	return os.WriteFile(path, formatted, 0o644)
}

// faceImports 补面需要追加的 import 路径。
func faceImports(ctx renderCtx, face Face) []string {
	var imports []string
	if face == FaceJob {
		imports = append(imports,
			"context",
			"log/slog",
			ctx.ModuleImportPath("internal/core"),
		)
	}
	if face == FaceConsumer {
		imports = append(imports,
			"context",
			ctx.ModuleImportPath("consumer"),
			"github.com/gomooth/pkg/mq",
		)
	}
	if info, ok := httpFaces[face]; ok {
		imports = append(imports, ctx.ModuleImportPath(info.Dir))
	}
	return imports
}

// ModuleImportPath 模块内包的 import 路径。
func (c renderCtx) ModuleImportPath(sub string) string {
	return "server-api/modules/" + c.Name + "/" + sub
}

// faceRegisterBlock 面的 Register 登记块（与 module.go.tmpl 的面段一致）。
func faceRegisterBlock(ctx renderCtx, face Face) string {
	var sb strings.Builder
	if info, ok := httpFaces[face]; ok {
		fmt.Fprintf(&sb, "\t// %s：挂载 %s 模块路由\n", info.PortDesc, ctx.Name)
		fmt.Fprintf(&sb, "\tregistry.RegisterRoutes(registry.%s, %s.Register)\n\n", info.Port, info.Dir)
	}
	if face == FaceJob {
		sb.WriteString("\t// 定时任务示例：每 10 分钟执行（业务入口在 internal/core）\n")
		sb.WriteString("\tregistry.RegisterJob(registry.Job{\n")
		fmt.Fprintf(&sb, "\t\tName: %q,\n", ctx.Name+".simple")
		sb.WriteString("\t\tSpec: \"*/10 * * * *\",\n")
		fmt.Fprintf(&sb, "\t\tRun:  core.Run%s,\n", ctx.Title)
		sb.WriteString("\t})\n\n")
		sb.WriteString("\t// 一次性命令示例：-mode=cmd -cmd.name=" + ctx.Name + "-simple -cmd.args=key:value\n")
		sb.WriteString("\tregistry.RegisterCommand(registry.Command{\n")
		fmt.Fprintf(&sb, "\t\tName: %q,\n", ctx.Name+"-simple")
		sb.WriteString("\t\tRun: func(ctx context.Context, args map[string]string) error {\n")
		fmt.Fprintf(&sb, "\t\t\tslog.DebugContext(ctx, %q, \"args\", args)\n", ctx.Name+" simple command")
		fmt.Fprintf(&sb, "\t\t\treturn core.Run%s(ctx)\n", ctx.Title)
		sb.WriteString("\t\t},\n")
		sb.WriteString("\t})\n\n")
	}
	if face == FaceConsumer {
		sb.WriteString("\t// 消费者示例：redis 引擎（引擎由 [consumer].engine 决定，业务处理在面包 consumer/）\n")
		sb.WriteString("\tregistry.RegisterConsumer(registry.Consumer{\n")
		sb.WriteString("\t\tEngine: \"redis\",\n")
		fmt.Fprintf(&sb, "\t\tTopic:  %q,\n", ctx.Name)
		fmt.Fprintf(&sb, "\t\tHandle: bridgeHandler(consumer.%sHandler),\n", ctx.Title)
		sb.WriteString("\t})\n\n")
	}
	return sb.String()
}

// blockRegisterMark 登记块的身份标记（已含该面登记则跳过插入）。
func blockRegisterMark(face Face, ctx renderCtx) string {
	switch face {
	case FaceJob:
		return "registry.RegisterJob("
	case FaceConsumer:
		return "registry.RegisterConsumer("
	default:
		if info, ok := httpFaces[face]; ok {
			return fmt.Sprintf("registry.RegisterRoutes(registry.%s, %s.Register)", info.Port, info.Dir)
		}
	}
	return ""
}

// bridgeHandlerSrc consumer 面的适配器函数源码（module.go.tmpl 同款）。
const bridgeHandlerSrc = `// bridgeHandler 将 mq.IHandler 适配为 registry 的归一化 Handle 签名。
func bridgeHandler(h mq.IHandler) func(ctx context.Context, topic string, payload []byte) error {
	return func(ctx context.Context, topic string, payload []byte) error {
		return h.Handle(ctx, mq.Message{Data: payload, Queue: topic})
	}
}
`

// hasImportLine 行级 import 判断：非注释、trim 后恰为带引号的 import 路径
// （I1：全文子串会被注释里的路径误命中，导致真实 import 追加被跳过）。
func hasImportLine(src, imp string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if trimmed == `"`+imp+`"` {
			return true
		}
	}
	return false
}

// appendImport 在 import 块尾（首个 `)` 前）追加一行 import；无 import 块则报错。
func appendImport(src, imp string) (string, error) {
	lines := strings.Split(src, "\n")
	closeIdx := -1
	inImport := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "import (" {
			inImport = true
			continue
		}
		if inImport && trimmed == ")" {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return "", fmt.Errorf("模块装配文件缺少 import 块，无法追加 %s（请手工补）", imp)
	}
	quoted := "\t" + `"` + imp + `"`
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:closeIdx]...)
	out = append(out, quoted)
	out = append(out, lines[closeIdx:]...)
	return strings.Join(out, "\n"), nil
}

// insertRegisterBlock 在 NOTE 锚行前插入登记块；锚缺失时插在 `func Register() {` 行后。
func insertRegisterBlock(src, block string) (string, error) {
	lines := strings.Split(src, "\n")
	anchorIdx := -1
	for i, line := range lines {
		if strings.Contains(line, noteAnchor) {
			anchorIdx = i
			break
		}
	}
	if anchorIdx < 0 {
		for i, line := range lines {
			if strings.Contains(line, "func Register() {") {
				anchorIdx = i + 1
				break
			}
		}
	}
	if anchorIdx < 0 {
		return "", fmt.Errorf("模块装配文件无 NOTE 锚点也无 Register 函数，无法插入登记（请手工登记后重跑 mooth 重生成清单）")
	}

	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines)+1)
	out = append(out, lines[:anchorIdx]...)
	out = append(out, blockLines...)
	out = append(out, lines[anchorIdx:]...)
	return strings.Join(out, "\n"), nil
}
