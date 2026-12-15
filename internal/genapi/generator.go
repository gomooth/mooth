package genapi

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/gomooth/mooth/internal/importfmt"
	"github.com/gomooth/mooth/internal/moothpaths"
)

// templateFS 模板资产内嵌（随二进制分发——安装产物不依赖源码磁盘路径）。
//
//go:embed templates/*.tmpl
var templateFS embed.FS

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
	Force        bool            // --force：用生成结果覆盖内容不同的文件（覆盖前原文件先备份到 .mooth/gen-backup/）
	DryRun       bool            // --dry-run：只列出将要写入与将会冲突的文件，不写入任何文件或目录
	// ConfirmOverwrite 未加 Force 时逐文件询问是否覆盖（交互形态由命令层注入）：
	// 返回 true 表示同意覆盖该文件（同样先备份）；返回错误表示确认被中止
	// （如 Ctrl+C）——生成立即结束、不再询问后续文件，此前同意的文件也不写盘
	// （确认阶段先于任何写盘）；nil 表示不询问，遇到内容不同的文件直接报错。
	ConfirmOverwrite func(path string) (bool, error)
}

// FilePlan 单个目标文件的比对结果（PlanFiles 产物，零写盘）：目标不存在或内容
// 相同可直接写入/跳过；Diverged 为真表示文件已存在且与生成结果不同——默认不覆盖。
type FilePlan struct {
	Path     string // 相对项目根的路径
	Content  string // 将要写入的内容（已格式化）
	Exists   bool   // 目标文件已存在
	Diverged bool   // 已存在且内容与生成结果不同
}

// RunReport 一次生成的落盘结果：Written 列出本次实际写入的文件（相对项目根），
// 含域文件与错误码、词条、面壳挂载的联动改写。
type RunReport struct {
	Written []string
}

// faceDirs 面端口 → 面壳目录名映射。
var faceDirs = map[string]string{
	"user":    "userapi",
	"admin":   "adminapi",
	"openapi": "openapi",
}

// 备份目录：被覆盖文件的原件复制到 <项目根>/.mooth/gen-backup/<YYYYMMDD-HHMMSS>/<原相对路径>。
// 目录自带内容为 * 的 .gitignore——整个目录不出现在 git status 里，不会被
// 连同生成结果一并提交，也不挡 upgrade-template 的工作树干净闸（未跟踪项
// 按未提交改动拒绝升级）。
const (
	backupRootDir    = moothpaths.GenBackupDir
	backupTimeLayout = "20060102-150405"
)

// GenerateAPI 生成完整的API代码（新模块结构）：
// controller/router 落 modules/<m>/<face>/<domain>/（域目录），
// service/request/response 落 modules/<m>/internal/service/<face>/<domain>/（能力包），
// 路由分组文件为域目录下的 router.go（package <domain>，导出 Register）。
//
// 生成前逐个目标文件与磁盘现状比对：文件不存在或内容相同才会写入或跳过；内容
// 不同的文件默认不覆盖——未加 Force 且未逐文件确认时报错，列出文件与出路
// （加 Force 覆盖，或手工合并后重跑）；逐文件确认全部不同意时同样零写盘。
// 确认覆盖的文件（Force 或逐文件同意）先把原文件备份到 .mooth/gen-backup/
// 再写入。DryRun 只列清单，不写盘。
func GenerateAPI(info APIInfo) error {
	_, err := GenerateAPIWithReport(info)
	return err
}

// GenerateAPIWithReport GenerateAPI 的带落盘结果版本：调用方据 Written 是否为空
// 决定收尾动作（没有写入任何文件时没有可验证的对象），并在收尾自检通过后
// 自行打印完成提示——生成器只报告过程，不打印完成。
func GenerateAPIWithReport(info APIInfo) (RunReport, error) {
	var report RunReport
	plans, info, err := planFiles(info)
	if err != nil {
		return report, err
	}
	projectRoot, err := os.Getwd()
	if err != nil {
		return report, fmt.Errorf("获取工作目录失败: %v", err)
	}

	fmt.Printf("开始生成API: %s/%s/%s\n", info.Module, info.FaceDir, info.Domain)
	fmt.Printf("域描述: %s\n", info.Description)
	fmt.Printf("复数形式: %s\n", info.PluralModule)
	fmt.Printf("支持的端点: %v\n", getEndpointNames(info.Endpoints))

	if info.DryRun {
		reportDryRun(plans, info)
		return report, nil
	}

	// 内容不同的文件：Force 全部覆盖；否则逐文件确认（交互形态）；都不满足即拒绝，
	// 拒绝先于任何写盘
	approved, declined, err := confirmOverwrites(plans, info)
	if err != nil {
		return report, err
	}
	// 逐文件确认全部不同意：与其它拒绝路径一样零写盘——尚未生成的域文件不创建，
	// 错误码、词条与面壳挂载三项联动也不执行
	if len(approved) == 0 && len(declined) > 0 {
		for _, p := range declined {
			fmt.Printf("未确认覆盖，保持原样: %s\n", p.Path)
		}
		return report, unconfirmedFilesError(declined)
	}

	var toBackup []string
	for _, p := range plans {
		if approved[p.Path] {
			toBackup = append(toBackup, p.Path)
		}
	}
	backupDir, err := backupFiles(projectRoot, toBackup)
	if err != nil {
		return report, err
	}

	for _, p := range plans {
		target := filepath.Join(projectRoot, p.Path)
		switch {
		case !p.Exists:
			if err := writeProduct(target, p.Content); err != nil {
				return report, err
			}
			fmt.Printf("生成文件: %s\n", p.Path)
		case !p.Diverged:
			fmt.Printf("内容相同，跳过: %s\n", p.Path)
			continue
		case !approved[p.Path]:
			fmt.Printf("未确认覆盖，保持原样: %s\n", p.Path)
			continue
		default:
			if err := writeProduct(target, p.Content); err != nil {
				return report, err
			}
			fmt.Printf("已备份并覆盖: %s（原文件备份于 %s）\n", p.Path, filepath.Join(backupDir, p.Path))
		}
		report.Written = append(report.Written, p.Path)
	}
	if backupDir != "" {
		fmt.Printf("覆盖前的原文件已备份到 %s/：仅供找回，确认后可删除，不要提交\n", backupDir)
	}

	// ecode/langs 联动（域五文件落盘后、面壳挂载前）——域 NotFound 码
	// 与词条自动登记，产物即教程；幂等（同域重跑零重复追加）。三项联动只追加
	// 不覆盖既有内容，执行前后对拍其目标文件得出实际改写的文件
	linkTargets := linkTargetPaths(projectRoot, info)
	before := readFiles(linkTargets)

	code, err := appendDomainEcode(projectRoot, info.Module, info.ModuleTitle)
	if err != nil {
		return report, err
	}
	if err := insertLangEntries(projectRoot, info.Module, code); err != nil {
		return report, err
	}

	// 面壳自动挂载（幂等；锚缺失/同包名冲突报错指路，产物不回滚；
	// 默认挂受保护组 protected，--public 显式公开；V4 形态面壳触发升级门禁）
	if err := mountDomain(projectRoot, info.Module, info.FaceDir, info.Domain, info.Public); err != nil {
		return report, err
	}

	// 词条骨架可能连带新建语言文件，执行后重扫目标集合
	for _, path := range linkTargetPaths(projectRoot, info) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if string(data) != before[path] {
			report.Written = append(report.Written, relativePath(path))
		}
	}

	if len(declined) > 0 {
		return report, unconfirmedFilesError(declined)
	}

	return report, nil
}

// PlanFiles 生成前逐个目标文件比对（零写盘）：渲染域五文件并与磁盘现状比较，
// 给出每个文件的存在性与内容差异。入参校验、模块树与面壳存在性校验、模板渲染
// 与格式化失败都在此报错——先于任何目录创建。
func PlanFiles(info APIInfo) ([]FilePlan, error) {
	plans, _, err := planFiles(info)
	return plans, err
}

// planFiles PlanFiles 的内部形态：同时返回衍生字段补齐后的 info（生成阶段复用）。
func planFiles(info APIInfo) ([]FilePlan, APIInfo, error) {
	info, err := prepareInfo(info)
	if err != nil {
		return nil, info, err
	}
	projectRoot, err := os.Getwd()
	if err != nil {
		return nil, info, fmt.Errorf("获取工作目录失败: %v", err)
	}
	if err := checkTarget(projectRoot, info); err != nil {
		return nil, info, err
	}

	targets := domainTargets(info)
	plans := make([]FilePlan, 0, len(targets))
	for _, tgt := range targets {
		content, err := tgt.render(info)
		if err != nil {
			return nil, info, fmt.Errorf("渲染 %s 失败: %w", tgt.rel, err)
		}
		// 落盘前 gofmt 规范化，产物即 make fmt 等价形态；模板渲染语法破坏即报错
		// 带文件名，不落盘
		formatted, err := importfmt.Format(tgt.rel, []byte(content))
		if err != nil {
			return nil, info, fmt.Errorf("格式化 %s 失败（模板渲染产物语法破坏，不落盘）: %w", tgt.rel, err)
		}

		plan := FilePlan{Path: tgt.rel, Content: string(formatted)}
		existing, err := os.ReadFile(filepath.Join(projectRoot, tgt.rel))
		switch {
		case err == nil:
			plan.Exists = true
			plan.Diverged = string(existing) != plan.Content
		case errors.Is(err, os.ErrNotExist):
		default:
			return nil, info, fmt.Errorf("读取 %s 失败: %w", tgt.rel, err)
		}
		plans = append(plans, plan)
	}
	return plans, info, nil
}

// prepareInfo 衍生字段补齐与入参校验。
func prepareInfo(info APIInfo) (APIInfo, error) {
	if info.Domain == "" {
		info.Domain = info.Module
	}
	// domain 与 module 同为标识符来源（包名/函数名/目录名），同规则校验
	if err := validateIdentifier("domain", info.Domain); err != nil {
		return info, err
	}
	if err := validateIdentifier("module", info.Module); err != nil {
		return info, err
	}
	info.PluralModule = toPlural(info.Domain)
	info.ModuleTitle = toTitle(info.Domain)
	faceDir, ok := faceDirs[info.Port]
	if !ok {
		return info, fmt.Errorf("无效的端口 %q，合法值: user, admin, openapi", info.Port)
	}
	info.FaceDir = faceDir
	return info, nil
}

// checkTarget 目标模块树与面壳必须已存在（typo 静默生成孤儿树——无 Register、
// 不进清单、不可编译；模块无该面时先 add-face。校验先于任何目录创建，报错后零残留）。
func checkTarget(projectRoot string, info APIInfo) error {
	if _, err := os.Stat(filepath.Join(projectRoot, "modules", info.Module)); err != nil {
		return fmt.Errorf("模块 %s 不存在于 modules/ 下（先用 mooth new-module %s 创建）", info.Module, info.Module)
	}
	shellPath := filepath.Join(projectRoot, "modules", info.Module, info.FaceDir, "main.go")
	if _, err := os.Stat(shellPath); err != nil {
		return fmt.Errorf("模块 %s 无 %s 面壳（modules/%s/%s/main.go 不存在），先用 mooth add-face %s --face %s", info.Module, info.FaceDir, info.Module, info.FaceDir, info.Module, info.Port)
	}
	return nil
}

// fileTarget 一个目标文件：相对项目根的落点与内容渲染函数。
type fileTarget struct {
	rel    string
	render func(APIInfo) (string, error)
}

// domainTargets 域五文件的落点（顺序即清单与写入顺序）。
func domainTargets(info APIInfo) []fileTarget {
	apiDir := filepath.Join("modules", info.Module, info.FaceDir, info.Domain)
	svcDir := filepath.Join("modules", info.Module, "internal", "service", info.Port, info.Domain)
	return []fileTarget{
		{filepath.Join(apiDir, "controller.go"), generateController},
		{filepath.Join(svcDir, "service.go"), generateService},
		{filepath.Join(svcDir, "request.go"), generateRequest},
		{filepath.Join(svcDir, "response.go"), generateResponse},
		{filepath.Join(apiDir, "router.go"), generateRoute},
	}
}

// confirmOverwrites 内容不同的文件的覆盖确认：Force 全部同意；否则调用逐文件
// 确认（交互形态注入），未同意的记入 declined；没有确认途径时直接拒绝。
// 返回的 approved 以目标文件路径为键。
func confirmOverwrites(plans []FilePlan, info APIInfo) (approved map[string]bool, declined []FilePlan, err error) {
	approved = map[string]bool{}
	var diverged []FilePlan
	for _, p := range plans {
		if p.Diverged {
			diverged = append(diverged, p)
		}
	}
	if len(diverged) == 0 {
		return approved, nil, nil
	}
	if info.Force {
		for _, p := range diverged {
			approved[p.Path] = true
		}
		return approved, nil, nil
	}
	if info.ConfirmOverwrite == nil {
		return approved, nil, divergedFilesError(diverged)
	}
	for _, p := range diverged {
		yes, err := info.ConfirmOverwrite(p.Path)
		if err != nil {
			// 确认被中止（如 Ctrl+C）：立即结束，不再询问后续文件；此时任何
			// 文件都尚未写盘（确认先于备份与写入），此前同意的也不写入
			return nil, nil, err
		}
		if yes {
			approved[p.Path] = true
		} else {
			declined = append(declined, p)
		}
	}
	return approved, declined, nil
}

// divergedFilesError 未加覆盖确认时的拒绝文案：列出内容不同的文件与两条出路。
func divergedFilesError(diverged []FilePlan) error {
	return fmt.Errorf("有 %d 个文件已存在且与生成结果不同，未覆盖：\n%s确认用生成结果覆盖请加 --force（覆盖前原文件备份到 %s/），或手工合并后重跑",
		len(diverged), listItems(pathsOf(diverged)), backupRootDir)
}

// unconfirmedFilesError 逐文件确认后仍未获同意的文件：保持原样，须手工合并。
func unconfirmedFilesError(declined []FilePlan) error {
	return fmt.Errorf("有 %d 个文件未确认覆盖，保持原样：\n%s请手工合并这些文件后重跑，或加 --force 覆盖",
		len(declined), listItems(pathsOf(declined)))
}

// reportDryRun 预演报告：将要写入与将会冲突的两类清单（不写盘）。带 --public
// 时提示挂载联动不执行、其生效规则在正式生成时才确定，避免预演输出被当成
// 挂载结论。
func reportDryRun(plans []FilePlan, info APIInfo) {
	var toWrite, conflicts []string
	for _, p := range plans {
		switch {
		case p.Diverged:
			conflicts = append(conflicts, p.Path)
		case !p.Exists:
			toWrite = append(toWrite, p.Path)
		}
	}
	fmt.Println("--dry-run 预演：不写入任何文件")
	fmt.Print(listLines("将要写入的文件（尚不存在）：", toWrite))
	if info.Force {
		fmt.Print(listLines("将覆盖的文件（已存在且内容与生成结果不同，覆盖前原文件备份到 "+backupRootDir+"/）：", conflicts))
	} else {
		fmt.Print(listLines("将会冲突的文件（已存在且内容与生成结果不同）：", conflicts))
		if len(conflicts) > 0 {
			fmt.Println("正式生成会拒绝并报错：确认覆盖请加 --force，或手工合并后重跑")
		}
	}
	if len(toWrite) == 0 && len(conflicts) == 0 {
		fmt.Println("所有文件均与生成结果一致，正式生成不会改动任何文件")
	}
	fmt.Println("错误码、词条与面壳挂载三项联动在预演中不执行（正式生成时幂等补齐，不覆盖既有内容）")
	if info.Public {
		fmt.Println("--public 的挂载改动属面壳联动，预演中不执行：域已挂载则 --public 未生效（重跑不改挂公开组），未挂载才在正式生成时挂公开组")
	}
}

// listLines 清单输出：标题行 + 缩进的条目行（「  - 」起行），空清单给「（无）」。
func listLines(title string, items []string) string {
	if len(items) == 0 {
		return title + "\n  （无）\n"
	}
	return title + "\n" + listItems(items)
}

// listItems 条目行（每行「  - <条目>」）。
func listItems(items []string) string {
	var b strings.Builder
	for _, item := range items {
		b.WriteString("  - " + item + "\n")
	}
	return b.String()
}

// pathsOf 文件清单的路径。
func pathsOf(plans []FilePlan) []string {
	paths := make([]string, 0, len(plans))
	for _, p := range plans {
		paths = append(paths, p.Path)
	}
	return paths
}

// linkTargetPaths 错误码、词条与面壳挂载三项联动可能改写的文件（绝对路径）。
func linkTargetPaths(projectRoot string, info APIInfo) []string {
	moduleDir := filepath.Join(projectRoot, "modules", info.Module)
	paths := []string{
		filepath.Join(moduleDir, "internal", "ecode", "ecode.go"),
		filepath.Join(moduleDir, info.FaceDir, "main.go"),
	}
	langs, err := filepath.Glob(filepath.Join(moduleDir, "langs", "*.json"))
	if err != nil {
		return paths
	}
	return append(paths, langs...)
}

// readFiles 一组文件的内容快照（读不到的文件不入表，按空内容参与比较）。
func readFiles(paths []string) map[string]string {
	snapshot := make(map[string]string, len(paths))
	for _, path := range paths {
		if data, err := os.ReadFile(path); err == nil {
			snapshot[path] = string(data)
		}
	}
	return snapshot
}

// backupFiles 覆盖前备份：把 rels（相对项目根）复制到
// .mooth/gen-backup/<YYYYMMDD-HHMMSS>/<原相对路径>，返回本次备份目录（相对
// 项目根）。没有文件需要备份时不创建任何目录；全部复制成功后才返回，
// 调用方随即才可以覆盖。
func backupFiles(projectRoot string, rels []string) (string, error) {
	if len(rels) == 0 {
		return "", nil
	}
	base := filepath.Join(projectRoot, backupRootDir)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %v", err)
	}
	// .gitignore 先于备份文件写入：目录里一有内容就不会被 git 列出
	if err := os.WriteFile(filepath.Join(base, ".gitignore"), []byte("*"), 0o644); err != nil {
		return "", fmt.Errorf("写备份目录 .gitignore 失败: %v", err)
	}
	dir, err := reserveBackupDir(base, time.Now().Format(backupTimeLayout))
	if err != nil {
		return "", err
	}
	for _, rel := range rels {
		if err := copyFile(filepath.Join(projectRoot, rel), filepath.Join(dir, rel)); err != nil {
			return "", err
		}
	}
	return relativePath(dir), nil
}

// reserveBackupDir 在 base 下创建以时间戳命名的新备份目录；同名目录已存在
// （同一秒内再次覆盖）时改用「时间戳-2」「时间戳-3」……，先前的备份不会被覆盖。
func reserveBackupDir(base, stamp string) (string, error) {
	dir := filepath.Join(base, stamp)
	for n := 2; ; n++ {
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("创建备份目录失败: %v", err)
		}
		dir = filepath.Join(base, fmt.Sprintf("%s-%d", stamp, n))
	}
}

// copyFile 复制文件并保留权限位；目标已存在即报错（备份不覆盖旧备份）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %v", relativePath(src), err)
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %v", relativePath(src), err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("创建备份目录失败: %v", err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("创建备份 %s 失败: %v", relativePath(dst), err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("写入备份 %s 失败: %v", relativePath(dst), errors.Join(copyErr, closeErr))
	}
	return nil
}

// writeProduct 落盘生成结果（目录按需创建；内容已在比对阶段格式化）。
func writeProduct(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("写入文件失败: %v", err)
	}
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

// endpointOrder 端点的声明顺序（各模板按此序声明端点；端点清单的打印同序）。
var endpointOrder = []string{"paginate", "create", "detail", "modify", "delete"}

// getEndpointNames 已启用的端点名称，按端点声明顺序排列（map 遍历顺序每次
// 不同，直接遍历会让同一命令的输出逐次漂移）。声明顺序表之外的端点排在最后，
// 按名称排序。
func getEndpointNames(endpoints map[string]bool) []string {
	names := make([]string, 0, len(endpoints))
	known := make(map[string]bool, len(endpointOrder))
	for _, name := range endpointOrder {
		known[name] = true
		if endpoints[name] {
			names = append(names, name)
		}
	}
	var extra []string
	for name, enabled := range endpoints {
		if enabled && !known[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	return append(names, extra...)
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

// loadTemplate 从内嵌文件系统加载模板。
func loadTemplate(templateName string) (string, error) {
	content, err := templateFS.ReadFile("templates/" + templateName)
	if err != nil {
		return "", fmt.Errorf("读取模板文件失败: %s: %v", templateName, err)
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
