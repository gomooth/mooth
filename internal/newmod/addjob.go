package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gomooth/mooth/internal/importfmt"
)

// jobNameRe 任务名规则：`模块.动作` 形态（example.simple 先例）——小写字母
// 数字段、点分隔、至少两段。
var jobNameRe = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)+$`)

// AddJobOptions add-job 命令参数。
type AddJobOptions struct {
	Module     string // 目标模块名（须已存在）
	Name       string // 任务名：`模块.动作`（如 demo.cleanup，至少两段）
	Spec       string // cron 调度表达式（非空即可，语法运行期 crontab 报错兜底）
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddJob 给既有模块追加一个定时任务（B5）：产 internal/core/<name_snake>.go
// 任务函数（func Run<Pascal>(ctx context.Context) error 骨架，自足仅 import
// context，措辞对齐 module.go.tmpl 的 job 演示 core.RunX 委托风格；文件已存在
// 报错不覆盖）；Register 登记块（registry.RegisterJob{Name, Spec, Run:
// core.Run<Pascal>}）插任务分 kind 锚前（insertBeforeAnchor 回退链），模块文件
// 已含 Name: "<name>" 登记则跳过插入（幂等——此时返回 skippedRegistration=true，
// 命令层据此提示「新生成的 Run 函数未被接线，请核验既有登记」）；imports 只补
// core（登记块唯一引用，复用 B3 patchModuleFile 机制）。全程 gofmt 校验。
func AddJob(opts AddJobOptions) (skippedRegistration bool, err error) {
	if err := validateJobName(opts.Name); err != nil {
		return false, err
	}
	if opts.Spec == "" {
		return false, fmt.Errorf("spec 不能为空（cron 表达式，如 */10 * * * *；语法不强校验，运行期 crontab 报错兜底）")
	}

	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	root := filepath.Join(dir, opts.Module)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return false, fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）", opts.Module, root)
	}
	// V3 形态前置拒绝（Task 8 接线）：任何任务文件/登记落盘之前拦截
	if err := EnsureV4Module(root); err != nil {
		return false, err
	}
	if err := EnsureCorePackage(root); err != nil {
		return false, err
	}

	pascal := TopicPascal(opts.Name)
	snake := TopicSnake(opts.Name)
	if pascal == "" || !isIdentStart(pascal) {
		return false, fmt.Errorf("任务名 %q 无法生成合法标识符（各段须以字母开头）", opts.Name)
	}

	// 1. 任务函数文件：已存在报错不覆盖（拒绝发生在任何落盘之前）
	jobRel := filepath.Join("internal", "core", snake+".go")
	jobPath := filepath.Join(root, jobRel)
	if _, err := os.Stat(jobPath); err == nil {
		return false, fmt.Errorf("任务 %s 已存在（%s 不覆盖；如需调整请手工编辑）",
			opts.Name, jobPath)
	}

	// 2. 写任务函数文件（自足骨架，gofmt 校验落盘）
	if err := writeJobFile(jobPath, opts.Name, pascal); err != nil {
		return false, err
	}

	// 3. Register 登记（只补 core import；Name: "<name>" 已在则跳过插入）。
	// 跳过即孤儿路径：先读模块文件判 mark，把「登记未被本次写入」如实上报。
	modPath, err := moduleFile(root, opts.Module)
	if err != nil {
		return false, err
	}
	mark := fmt.Sprintf("Name: %q", opts.Name)
	if data, readErr := os.ReadFile(modPath); readErr == nil && containsMark(string(data), mark) {
		skippedRegistration = true
	}
	modCtx := renderCtx{Name: opts.Module, Title: toTitle(opts.Module)}
	block := jobRegisterBlock(opts.Name, opts.Spec, pascal)
	err = patchModuleFile(modPath,
		[]string{modCtx.ModuleImportPath("internal/core")},
		block,
		mark,
		[]string{anchorJob},
	)
	return skippedRegistration, err
}

// validateJobName 任务名规则校验：`模块.动作` 形态（小写字母数字段、点分隔、
// 至少两段；example.simple 先例）。
func validateJobName(name string) error {
	if !jobNameRe.MatchString(name) {
		return fmt.Errorf("任务名 %q 非法：须为 模块.动作 形态（小写字母数字与点、至少两段，如 demo.cleanup）", name)
	}
	return nil
}

// writeJobFile 落 core 任务函数文件（Run<Pascal> 骨架：自足仅 import context，
// 函数注释措辞对齐 core.go.tmpl 的 Run 演示形态），写回经 gofmt 校验。
func writeJobFile(path, name, pascal string) error {
	var sb strings.Builder
	sb.WriteString("package core\n\nimport (\n\t\"context\"\n)\n\n")
	fmt.Fprintf(&sb, "// Run%s %s 定时任务入口（骨架，业务实现待补）。\n", pascal, name)
	fmt.Fprintf(&sb, "func Run%s(ctx context.Context) error {\n", pascal)
	sb.WriteString("\t// TODO: 业务实现（模块演示形态见 core.go 的 RunDemo；\n")
	sb.WriteString("\t// 日志用 slog.DebugContext(ctx, ...) 携带链路）\n")
	sb.WriteString("\treturn nil\n}\n")

	formatted, err := importfmt.Format(path, []byte(sb.String()))
	if err != nil {
		return fmt.Errorf("任务骨架源码语法非法（内部错误，拒绝落盘）: %w", err)
	}
	return os.WriteFile(path, formatted, 0o644)
}

// jobRegisterBlock add-job 的 Register 登记块（对齐 module.go.tmpl 任务块形态：
// Name/Spec/Run 三字段，Run 为 core.Run<Pascal> 委托引用）。
func jobRegisterBlock(name, spec, pascal string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "\t// %s 定时任务：%s（业务入口在 internal/core）\n", name, spec)
	sb.WriteString("\tregistry.RegisterJob(registry.Job{\n")
	fmt.Fprintf(&sb, "\t\tName: %q,\n", name)
	fmt.Fprintf(&sb, "\t\tSpec: %q,\n", spec)
	fmt.Fprintf(&sb, "\t\tRun:  core.Run%s,\n", pascal)
	sb.WriteString("\t})\n\n")
	return sb.String()
}
