package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gomooth/mooth/internal/importfmt"
)

// cmdNameRe 命令名规则：`模块:动作` 或 `模块-动作` 形态（lang:reload /
// example-simple 先例）——小写字母数字段，分隔符 : - _ 任一，第二段可续 - _。
var cmdNameRe = regexp.MustCompile(`^[a-z0-9]+[:_-][a-z0-9_-]+$`)

// AddCmdOptions add-cmd 命令参数。
type AddCmdOptions struct {
	Module     string // 目标模块名（须已存在）
	Name       string // 命令名：`模块:动作` 或 `模块-动作`（如 lang:reload / example-simple）
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddCmd 给既有模块追加一个一次性命令（B6）：产 internal/core/<name_snake>.go
// 命令体函数（func Run<Pascal>(ctx context.Context, args map[string]string) error
// 骨架——与 add-job 的 Run 签名差异在多 args 参数，-cmd.args 经 map 透传；自足
// 仅 import context，文件已存在报错不覆盖）；Register 登记块
// （registry.RegisterCommand{Name, Run: 闭包委托}）插命令分 kind 锚前
// （insertBeforeAnchor 回退链），闭包形态对齐 module.go.tmpl 的 example-simple
// 演示（slog.DebugContext 记 args 后调 core.Run<Pascal>）；模块文件已含
// Name: "<name>" 登记则跳过插入（幂等——此时返回 skippedRegistration=true，
// 命令层据此提示「新生成的 Run 函数未被接线，请核验既有登记」，对齐 AddJob
// 先例）；imports 补齐 core/context/log/slog（闭包引用三包，复用 B3
// patchModuleFile 机制）。全程 gofmt 校验。
func AddCmd(opts AddCmdOptions) (skippedRegistration bool, err error) {
	if err := validateCmdName(opts.Name); err != nil {
		return false, err
	}

	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	root := filepath.Join(dir, opts.Module)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return false, fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）", opts.Module, root)
	}
	// V3 形态前置拒绝（Task 8 接线）：任何命令体文件/登记落盘之前拦截
	if err := EnsureV4Module(root); err != nil {
		return false, err
	}
	if err := EnsureCorePackage(root); err != nil {
		return false, err
	}

	pascal := cmdPascal(opts.Name)
	snake := cmdSnake(opts.Name)
	if pascal == "" || !isIdentStart(pascal) {
		return false, fmt.Errorf("命令名 %q 无法生成合法标识符（首段须以字母开头）", opts.Name)
	}

	// 1. 命令体文件：已存在报错不覆盖（拒绝发生在任何落盘之前）
	cmdRel := filepath.Join("internal", "core", snake+".go")
	cmdPath := filepath.Join(root, cmdRel)
	if _, err := os.Stat(cmdPath); err == nil {
		return false, fmt.Errorf("命令 %s 已存在（%s 不覆盖；如需调整请手工编辑）",
			opts.Name, cmdPath)
	}

	// 2. 写命令体文件（自足骨架，gofmt 校验落盘）
	if err := writeCmdFile(cmdPath, opts.Name, pascal); err != nil {
		return false, err
	}

	// 3. Register 登记（补 core/context/log/slog import；Name: "<name>" 已在则跳过插入）。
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
	block := cmdRegisterBlock(opts.Name, pascal)
	err = patchModuleFile(modPath,
		[]string{"context", "log/slog", modCtx.ModuleImportPath("internal/core")},
		block,
		mark,
		[]string{anchorCmd},
	)
	return skippedRegistration, err
}

// validateCmdName 命令名规则校验：`模块:动作` 或 `模块-动作` 形态（小写字母
// 数字段，分隔符 : - _；lang:reload / example-simple 先例）。
func validateCmdName(name string) error {
	if !cmdNameRe.MatchString(name) {
		return fmt.Errorf("命令名 %q 非法：须为 模块:动作 或 模块-动作 形态（小写字母数字，分隔符 : - _，如 lang:reload / example-simple）", name)
	}
	return nil
}

// cmdPascal 命令名 → 帕斯卡标识符："lang:reload" → "LangReload"（TopicPascal
// 复用，`:` 先归一为 `-` 再切词——命令名分隔符比 topic 多一个 `:`）。
func cmdPascal(name string) string {
	return TopicPascal(strings.ReplaceAll(name, ":", "-"))
}

// cmdSnake 命令名 → 蛇形文件名："lang:reload" → "lang_reload"（TopicSnake 复用，
// `:` 先归一为 `-`）。
func cmdSnake(name string) string {
	return TopicSnake(strings.ReplaceAll(name, ":", "-"))
}

// writeCmdFile 落 core 命令体文件（Run<Pascal>(ctx, args) 骨架：自足仅 import
// context，-cmd.args 以 map 参数透传；TODO 措辞指向模块装配文件的命令闭包
// 演示），写回经 gofmt 校验。
func writeCmdFile(path, name, pascal string) error {
	var sb strings.Builder
	sb.WriteString("package core\n\nimport (\n\t\"context\"\n)\n\n")
	fmt.Fprintf(&sb, "// Run%s %s 一次性命令入口（骨架，业务实现待补）。\n", pascal, name)
	fmt.Fprintf(&sb, "func Run%s(ctx context.Context, args map[string]string) error {\n", pascal)
	sb.WriteString("\t// TODO: 业务实现（模块演示形态见模块装配文件的 example-simple 命令闭包；\n")
	sb.WriteString("\t// 日志用 slog.DebugContext(ctx, \"...\", \"args\", args) 携带链路与参数）\n")
	sb.WriteString("\treturn nil\n}\n")

	formatted, err := importfmt.Format(path, []byte(sb.String()))
	if err != nil {
		return fmt.Errorf("命令骨架源码语法非法（内部错误，拒绝落盘）: %w", err)
	}
	return os.WriteFile(path, formatted, 0o644)
}

// cmdRegisterBlock add-cmd 的 Register 登记块（对齐 module.go.tmpl 命令块形态：
// Name + Run 闭包，闭包内 slog.DebugContext 记 args 后委托 core.Run<Pascal>(ctx, args)）。
func cmdRegisterBlock(name, pascal string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "\t// %s 一次性命令：-mode=cmd -cmd.name=%s -cmd.args=key:value（业务入口在 internal/core）\n", name, name)
	sb.WriteString("\tregistry.RegisterCommand(registry.Command{\n")
	fmt.Fprintf(&sb, "\t\tName: %q,\n", name)
	sb.WriteString("\t\tRun: func(ctx context.Context, args map[string]string) error {\n")
	fmt.Fprintf(&sb, "\t\t\tslog.DebugContext(ctx, %q, \"args\", args)\n", name+" command")
	fmt.Fprintf(&sb, "\t\t\treturn core.Run%s(ctx, args)\n", pascal)
	sb.WriteString("\t\t},\n")
	sb.WriteString("\t})\n\n")
	return sb.String()
}
