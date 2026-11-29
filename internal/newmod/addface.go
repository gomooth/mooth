package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gomooth/mooth/internal/anchor"
)

// 分 kind 登记锚点（module.go.tmpl 生成；对应 kind 的新登记插在锚行之前，GC 逐字）。
// B3-B6 的增量插入（add-consumer/add-job/add-cmd 等）共用这套锚与 insertBeforeAnchor。
const (
	anchorFace     = "// NOTE: 新面登记加在此处之前"
	anchorJob      = "// NOTE: 新任务登记加在此处之前"
	anchorCmd      = "// NOTE: 新命令登记加在此处之前"
	anchorConsumer = "// NOTE: 新消费者登记加在此处之前"
)

// anchorLegacy 旧版单锚（分 kind 锚铺开前 mooth 生成的模块）——回退链兼容用。
const anchorLegacy = "// NOTE: 新面/新任务的登记加在此处之前"

// AddFaceOptions add-face 命令参数。
type AddFaceOptions struct {
	Module     string // 目标模块名（须已存在）
	Face       Face   // 补的面（单面）
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddFace 给既有模块补面（M5）：渲染该面的文件（面壳 + 能力包，复用 M3 面渲染），
// 在模块装配文件（module.go，旧形态 <name>.go）的 Register 内按分 kind NOTE 锚点追加登记（回退链兼容旧单锚，
// 既有手改内容不重排），同步重生成模块清单。模块不存在 / 面已存在 / 非法面名 → error。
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
	// V3 形态前置拒绝（Task 8 接线）：任何面文件渲染/登记补丁之前拦截
	if err := EnsureV4Module(root); err != nil {
		return err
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

	// 1.5 topics 词汇表回接（B3）：consumer 面的 topics.go 已存在（手写/前序追加）但缺
	// 模块演示常量 Topic<Title> 时，经 AppendTopicConst 锚前追加——闭合「已存在缺常量
	// → 登记红引用」的边界路径（不覆盖语义不变：手写内容原样保留；常量已在则跳过）。
	if opts.Face == FaceConsumer {
		if err := AppendTopicConst(filepath.Join(root, "internal", "core", "topics.go"), ctx.Name); err != nil {
			return err
		}
	}

	// 2. 模块根 Register 追加登记（import + 登记块）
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
		module, mErr := moduleFile(root, name)
		if mErr != nil {
			return mErr
		}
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

// patchModuleRegister 在模块装配文件（moduleFile 定位）追加面登记：import 块尾插 import、
// 分 kind 锚行前插登记块（回退链见 insertBeforeAnchor）。
// 改写后经 gofmt 校验（语法破坏即报错，不落盘）。B3 起通用补丁引擎沉淀于
// patchModuleFile（addfeature.go，与 add-consumer 等增量命令共用）。
func patchModuleRegister(root string, ctx renderCtx, face Face) error {
	mf, err := moduleFile(root, ctx.Name)
	if err != nil {
		return err
	}
	return patchModuleFile(mf,
		faceImports(ctx, face),
		faceRegisterBlock(ctx, face),
		blockRegisterMark(face, ctx),
		faceAnchors(face),
	)
}

// faceAnchors 面登记块的插入锚（按 kind 取；job 块同时登记任务与命令，
// 取首命中者）。无锚的面（未知面）返回 nil——由调用侧 blockRegisterMark 守卫。
func faceAnchors(face Face) []string {
	switch face {
	case FaceJob:
		return []string{anchorJob, anchorCmd}
	case FaceConsumer:
		return []string{anchorConsumer}
	default:
		if _, ok := httpFaces[face]; ok {
			return []string{anchorFace}
		}
	}
	return nil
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
			ctx.ModuleImportPath("internal/core"),
			"server-api/internal/mqhelper",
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
		sb.WriteString("\t// 消费者示例：redis 引擎声明（引擎由 [consumer].engine 决定，业务处理在面 consumer/）\n")
		sb.WriteString("\tregistry.RegisterConsumer(registry.Consumer{\n")
		sb.WriteString("\t\tEngine: \"redis\",\n")
		fmt.Fprintf(&sb, "\t\tTopic:  core.Topic%s,\n", ctx.Title)
		fmt.Fprintf(&sb, "\t\tHandle: mqhelper.BridgeHandler(consumer.%sHandler),\n", ctx.Title)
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

// registerMethodAnchorRe V4 生命周期方法形态的 Register 声明行（module 接收者，
// 指针/值接收均可）——回退链末段的插入锚。V3 包级函数形态不再兼容命中：各
// add* 入口经 EnsureV4Module 前置拒绝 V3，回退链不与其共存（旧字面匹配已删）。
var registerMethodAnchorRe = regexp.MustCompile(`(?m)^func \(\w+ \*?module\) Register\(\) \{`)

// insertBeforeAnchor 在登记锚行前插入块（B2 起分 kind 锚）。回退链：
// 首命中的 kind 锚行前 → 旧单锚行前 → V4 Register 方法（module 接收者）声明行后；
// 都无则报错。锚查找与插入几何经 internal/anchor 共享原语（engineenable 同源，
// 防语义分叉）。
func insertBeforeAnchor(src, block string, anchors ...string) (string, error) {
	if out, ok := anchor.InsertBefore(src, block, anchors...); ok {
		return out, nil
	}
	if out, ok := anchor.InsertBefore(src, block, anchorLegacy); ok {
		return out, nil
	}
	if loc := registerMethodAnchorRe.FindStringIndex(src); loc != nil {
		// 块落 Register 方法体首（命中行后），几何与锚前插入同一
		line := strings.Count(src[:loc[0]], "\n")
		return anchor.InsertBeforeIndex(src, line+1, block), nil
	}
	return "", fmt.Errorf("模块装配文件无登记锚点也无 Register 方法，无法插入登记（请手工登记后重跑 mooth 重生成清单）")
}
