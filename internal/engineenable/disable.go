package engineenable

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// WiredEngines 仓根 engines.go 里已接线的可连带启用引擎（字母序）。
// engines.go 不在（非模板仓根）返回空且不报错。redis 是模板自带的缺省
// 引擎，不在返回值内。
func WiredEngines(repoRoot string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, EnginesRelPath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读 %s 失败: %w", EnginesRelPath, err)
	}
	var engines []string
	for engine := range Drivers {
		if IsEnabled(string(data), engine) {
			engines = append(engines, engine)
		}
	}
	slices.Sort(engines)
	return engines, nil
}

// ManualTeardownSteps 手工拆除引擎接线的步骤（每步一条），供报告与提示
// 复用——mooth 不自动拆的接线（手工接线、被手改）按这些步骤人工处理。
func ManualTeardownSteps(engine string) []string {
	return []string{
		"删除 " + EnginesRelPath + " 中 " + engine + " 的消费与生产两个注册块及其 import 行",
		"删除 storage/config/config.example.toml 与 storage/config/config.toml 中的 [consumer." + engine + "] 与 [producer." + engine + "] 段",
		"执行 go mod tidy",
	}
}

// Disable Enable 的逆操作：拆除仓根里已无模块使用的引擎接线，报告打到
// 标准输出。拆除内容见 DisableTo。
func Disable(repoRoot, engine string) error {
	return DisableTo(os.Stdout, repoRoot, engine)
}

// DisableTo 同 Disable，报告写到 out（nil 为标准输出）。拆除范围与 Enable
// 写入的内容一一对应，报告写明每一步：
//
//	① engines.go：删除带标记注释的注册块（标记行与注册块一并删），以及
//	   因此不再被引用的 import 行
//	② 配置段：删除 storage/config/{config.example.toml,config.toml} 里该
//	   引擎的 [consumer.<engine>]、[producer.<engine>] 段（文件存在才动）
//	③ go mod tidy（驱动依赖随 import 行移除而移除）
//	④ 部署配置核对：storage/config/config.toml 的 [consumer].engine /
//	   [producer].engine 仍选中该引擎时打印警告并指路——只提示不改，部署
//	   决策归使用者（与启用侧「只接线不切引擎」同一口径）
//
// 只拆带标记的注册块。同引擎不带标记的注册块（手工接线或被手改）不动，
// 此时引擎没有彻底离线，import 行、配置段与依赖也都不动，报告说明保留
// 原因并给出手工步骤。引擎的注册块一处标记都没有时 engines.go 零改动：
// 还有不带标记的注册块就到此为止；注册块已经一处不剩（被手工删过）则只
// 清理遗留的配置段与驱动依赖。
// 标记注释不独占一行、或下方不是该引擎的注册块（文件被手改）按报错处理，
// 不改任何文件。
func DisableTo(out io.Writer, repoRoot, engine string) error {
	if out == nil {
		out = os.Stdout
	}
	drv, ok := Drivers[engine]
	if !ok {
		return fmt.Errorf("引擎 %q 无连带启用（可拆除: kafka, httpsqs, rabbitmq；redis 为缺省已接线）", engine)
	}
	enginesPath := filepath.Join(repoRoot, EnginesRelPath)
	data, err := os.ReadFile(enginesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("非模板仓根（cwd 须为模板仓根）：找不到 %s", EnginesRelPath)
		}
		return fmt.Errorf("读 %s 失败: %w", EnginesRelPath, err)
	}
	plan, err := planTeardown(string(data), engine)
	if err != nil {
		return err
	}
	if len(plan.blocks) == 0 && plan.unmarked > 0 {
		fmt.Fprintf(out, "⚠️  引擎 %s 已接线，但注册块不带 mooth 标记（手工接线或旧版 mooth 留下），接线未改动\n", engine)
		printManualTeardown(out, "如已无人使用请手工拆除", ManualTeardownSteps(engine))
		return nil
	}

	// ① engines.go
	if len(plan.blocks) == 0 {
		fmt.Fprintf(out, "🔓 清理引擎 %s 的接线遗留（%s 中已无它的注册块）:\n", engine, EnginesRelPath)
	} else {
		if err := os.WriteFile(enginesPath, []byte(plan.src), 0o644); err != nil {
			return fmt.Errorf("写 %s 失败: %w", EnginesRelPath, err)
		}
		fmt.Fprintf(out, "🔓 已拆除引擎 %s 接线:\n", engine)
		line := fmt.Sprintf("  - %s: 删除注册块 %d 处（%s）", EnginesRelPath, len(plan.blocks), strings.Join(plan.blocks, "、"))
		if len(plan.imports) > 0 {
			line += "，及随之不再引用的 import 行（" + strings.Join(plan.imports, "、") + "）"
		}
		fmt.Fprintln(out, line)
		if plan.unmarked > 0 {
			fmt.Fprintf(out, "⚠️  引擎 %s 仍有 %d 处注册块不带 mooth 标记，没有改动；引擎没有彻底离线，import 行、配置段与驱动依赖保留\n", engine, plan.unmarked)
			printManualTeardown(out, "如需彻底拆除请手工处理", ManualTeardownSteps(engine))
			return nil
		}
	}

	// ② 配置段
	removed, err := removeConfigSections(repoRoot, engine)
	if err != nil {
		return fmt.Errorf("%s 已改写，但配置段删除失败（%s 的接线已拆一半，请手工处理）: %w", EnginesRelPath, engine, err)
	}
	if line := describeConfigRemoval(removed); line != "" {
		fmt.Fprintf(out, "  - 配置段: %s\n", line)
	}

	// ③ tidy
	if err := runGo(repoRoot, "mod", "tidy"); err != nil {
		// engines.go 与配置段在 tidy 之前已改写——tidy 失败的返回路径同样要
		// 做部署配置核对，否则部署配置仍选中该引擎时使用者收不到「下次启动
		// 会失败」的警告
		warnDeployedEngineSelection(out, repoRoot, engine)
		return fmt.Errorf("%s 与配置段已改写，但 go mod tidy 失败（请手工执行 go mod tidy 排查；驱动 %s 此时仍在 go.mod）: %w", EnginesRelPath, drv.Pkg, err)
	}
	fmt.Fprintln(out, "  - 已执行 go mod tidy（驱动依赖随之移除）")

	// ④ 部署配置核对（只提示不改）：取值仍选中该引擎时，下次启动按取值查
	// 注册表构造引擎，注册表里已无此引擎即启动失败
	warnDeployedEngineSelection(out, repoRoot, engine)
	return nil
}

// DeployConfigRelPath 部署配置（相对仓根）：[consumer].engine /
// [producer].engine 引擎取值所在，消费/生产运行器据此构造引擎。示例配置不选
// 引擎，拆线核对只读这一份。
const DeployConfigRelPath = "storage/config/config.toml"

// warnDeployedEngineSelection 拆线之后的部署配置核对（只提示不改——部署决策
// 归使用者，与启用侧「只接线不切引擎」同一口径）：取值仍选中该引擎时打印
// 警告并指路。部署配置不存在或读不了时跳过（没有可核对的取值）。
func warnDeployedEngineSelection(out io.Writer, repoRoot, engine string) {
	data, err := os.ReadFile(filepath.Join(repoRoot, DeployConfigRelPath))
	if err != nil {
		return
	}
	hits := DeployedEngineSelections(string(data), engine)
	if len(hits) == 0 {
		return
	}
	fmt.Fprintf(out, "⚠️  部署配置 %s 的 %s 仍选中引擎 %s，而 %s 已没有它的注册块：下次启动会因该引擎未注册而失败，请改回已接线的引擎或删掉该取值（mooth 只接线，不替你改部署配置）\n",
		DeployConfigRelPath, strings.Join(hits, "、"), engine, EnginesRelPath)
}

// DeployedEngineSelections 部署配置文本里取值仍选中 engine 的项（形如
// [consumer].engine，consumer、producer 顺序）。只认 [consumer] / [producer]
// 段自身的 engine 键——部署决策所在；[consumer.<engine>] 等引擎子表与其它
// 段不算。没有命中返回空。
func DeployedEngineSelections(cfgSrc, engine string) []string {
	// engineInSection 各段自身 engine 键的取值（段头含方括号；段重复时以首个取值为准）
	engineInSection := map[string]string{}
	section := ""
	for _, raw := range strings.Split(cfgSrc, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") {
			// 段头可带行尾注释（[consumer] # 说明）
			section = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			continue
		}
		if section != "[consumer]" && section != "[producer]" {
			continue
		}
		if _, seen := engineInSection[section]; seen {
			continue
		}
		// 键值行可带行尾注释
		kv := strings.SplitN(strings.SplitN(line, "#", 2)[0], "=", 2)
		if len(kv) != 2 || strings.TrimSpace(kv[0]) != "engine" {
			continue
		}
		engineInSection[section] = strings.Trim(strings.TrimSpace(kv[1]), `"'`)
	}
	var hits []string
	for _, side := range []string{"[consumer]", "[producer]"} {
		if engineInSection[side] == engine {
			hits = append(hits, side+".engine")
		}
	}
	return hits
}

// printManualTeardown 报告里的手工步骤：引导语一行，步骤逐条缩进列出。
func printManualTeardown(out io.Writer, lead string, steps []string) {
	fmt.Fprintf(out, "   %s:\n", lead)
	for i, step := range steps {
		fmt.Fprintf(out, "   %d. %s\n", i+1, step)
	}
}

// teardownPlan 一次拆除对 engines.go 的改动（纯计算，落盘归 DisableTo）。
type teardownPlan struct {
	src      string   // 删除注册块与不再被引用的 import 行之后的源码
	blocks   []string // 删除的带标记注册块（消费 / 生产）
	imports  []string // 删除的 import 行的包路径
	unmarked int      // 同引擎不带标记、保留下来的注册块数
}

// engineBlock engines.go 里的一个引擎注册调用（mqhelper.RegisterEngine /
// RegisterProducer 的引擎名实参匹配）。
type engineBlock struct {
	kind    string // 消费 / 生产
	start   int    // 注册调用首行（1 基）
	end     int    // 注册调用末行（1 基）
	marked  bool   // 是否带该引擎的标记注释
	markers []int  // 标记注释所在的行（1 基，随注册块一并删除）
}

// MarkedBlocks engines.go 源文本里该引擎的注册块有几处带 mooth 标记、几处
// 不带（拆除只动带标记的，预演据此如实列出处置）。源文本语法非法、标记注释
// 不独占一行、或标记下方不是该引擎的注册块时报错。
func MarkedBlocks(enginesSrc, engine string) (marked, unmarked int, err error) {
	blocks, _, err := classifyBlocks(enginesSrc, engine)
	if err != nil {
		return 0, 0, err
	}
	for _, b := range blocks {
		if b.marked {
			marked++
		} else {
			unmarked++
		}
	}
	return marked, unmarked, nil
}

// classifyBlocks 定位 engine 在 engines.go 源文本里的注册块并标出哪些带
// 标记：注册块按语法树定位；标记是正文等于标记、独占一行、紧贴注册块首行
// 上方的注释——同一注释组里排在标记上方的其他注释（使用者写的说明）不影响
// 认定，拆除时不删。
// 正文等于标记、位置却不对的注释按报错处理（文件被手改，不敢自动拆）：标记
// 被挪到别的语句行尾时，若仍照「注册块上一行」整行删除，会连带删掉那一行上
// 的使用者代码，而删完的文件语法合法、照常落盘。
func classifyBlocks(src, engine string) ([]engineBlock, *ast.File, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, EnginesRelPath, src, parser.ParseComments)
	if err != nil {
		return nil, nil, fmt.Errorf("%s 语法非法，无法定位 %s 的注册块: %w", EnginesRelPath, engine, err)
	}
	blocks := engineBlocks(file, fset, engine)
	marker := engineMarker(engine)
	for _, group := range file.Comments {
		markers := markerComments(group, marker)
		if len(markers) == 0 {
			continue
		}
		for _, c := range markers {
			if !commentOwnsLine(fset, src, c) {
				return nil, nil, fmt.Errorf("%s 的标记 %q 不独占一行，须紧贴 %s 注册块的上方独占一行（文件被手改）", EnginesRelPath, marker, engine)
			}
		}
		// 标记须是注释组的最后一行：组内排在标记下方的注释会把它与注册块隔开
		last := group.List[len(group.List)-1]
		below := fset.Position(last.End()).Line + 1
		idx := slices.IndexFunc(blocks, func(b engineBlock) bool { return b.start == below })
		if idx < 0 || commentText(last) != marker {
			return nil, nil, fmt.Errorf("%s 的标记 %q 下方不是 %s 的注册块（文件被手改）", EnginesRelPath, marker, engine)
		}
		blocks[idx].marked = true
		for _, c := range markers {
			for n := fset.Position(c.Pos()).Line; n <= fset.Position(c.End()).Line; n++ {
				blocks[idx].markers = append(blocks[idx].markers, n)
			}
		}
	}
	return blocks, file, nil
}

// markerComments 注释组里正文等于 marker 的注释。
func markerComments(group *ast.CommentGroup, marker string) []*ast.Comment {
	var found []*ast.Comment
	for _, c := range group.List {
		if commentText(c) == marker {
			found = append(found, c)
		}
	}
	return found
}

// commentText 单条注释的正文（去掉注释符号与首尾空白）。
func commentText(comment *ast.Comment) string {
	return strings.TrimSpace((&ast.CommentGroup{List: []*ast.Comment{comment}}).Text())
}

// commentOwnsLine 注释是否独占所在行（注释之前、注释之后到行尾都只有空白）。
// 标记注释按整行随注册块删除，只有独占一行的注释才能这样删。
func commentOwnsLine(fset *token.FileSet, src string, comment *ast.Comment) bool {
	tokFile := fset.File(comment.Pos())
	start, end := fset.Position(comment.Pos()), fset.Position(comment.End())
	return strings.TrimSpace(src[tokFile.Offset(tokFile.LineStart(start.Line)):start.Offset]) == "" &&
		strings.TrimSpace(src[end.Offset:lineEnd(tokFile, end.Line)]) == ""
}

// lineEnd 指定行的行尾偏移（不含换行符）；文件的最后一行取到末尾。
func lineEnd(tokFile *token.File, line int) int {
	if line < tokFile.LineCount() {
		return tokFile.Offset(tokFile.LineStart(line + 1))
	}
	return tokFile.Size()
}

// planTeardown 计算拆除 engine 在 engines.go 源文本里的注册块之后的结果：
// 只删带标记的注册块（定位与标记认定见 classifyBlocks）；删完后不再被引用
// 的 import 行一并删除。
func planTeardown(src, engine string) (teardownPlan, error) {
	blocks, file, err := classifyBlocks(src, engine)
	if err != nil {
		return teardownPlan{}, err
	}

	var plan teardownPlan
	for _, b := range blocks {
		if b.marked {
			plan.blocks = append(plan.blocks, b.kind)
		} else {
			plan.unmarked++
		}
	}
	if len(plan.blocks) == 0 {
		plan.src = src
		return plan, nil
	}
	var blockLines []int
	for _, b := range blocks {
		if b.marked {
			// 标记注释独占注册块上方的行（classifyBlocks 的认定条件），整行
			// 删除不会带走别的内容；随注册块一并删除
			blockLines = append(blockLines, b.markers...)
			for n := b.start; n <= b.end; n++ {
				blockLines = append(blockLines, n)
			}
		}
	}
	plan.src = cutLines(src, blockLines)

	// 删掉注册块后不再被引用的 import 行：逐个 import 比较删除前后的引用情况
	after, err := parser.ParseFile(token.NewFileSet(), EnginesRelPath, plan.src, parser.ParseComments)
	if err != nil {
		return teardownPlan{}, fmt.Errorf("删除注册块后 %s 语法非法（未改动）: %w", EnginesRelPath, err)
	}
	for _, spec := range file.Imports {
		pkgPath, _ := strconv.Unquote(spec.Path.Value)
		name := importIdent(spec, pkgPath)
		if identUsed(file, name) && !identUsed(after, name) {
			plan.imports = append(plan.imports, pkgPath)
		}
	}
	if len(plan.imports) > 0 {
		plan.src = cutLines(plan.src, importLines(plan.src, plan.imports))
		plan.src = dropEmptyImportDecl(plan.src)
	}
	// 写回的 engines.go 保持 gofmt 形态（与写入注册块时格式化落盘相对）
	formatted, err := format.Source([]byte(plan.src))
	if err != nil {
		return teardownPlan{}, fmt.Errorf("删除 %s 的注册块后语法非法（未改动）: %w", EnginesRelPath, err)
	}
	plan.src = string(formatted)
	return plan, nil
}

// engineBlocks 收集源文件里该引擎的全部注册调用（按首行排序）。
func engineBlocks(file *ast.File, fset *token.FileSet, engine string) []engineBlock {
	var blocks []engineBlock
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "mqhelper" {
			return true
		}
		var kind string
		switch sel.Sel.Name {
		case "RegisterEngine":
			kind = "消费"
		case "RegisterProducer":
			kind = "生产"
		default:
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if name, err := strconv.Unquote(lit.Value); err != nil || name != engine {
			return true
		}
		blocks = append(blocks, engineBlock{
			kind:  kind,
			start: fset.Position(call.Pos()).Line,
			end:   fset.Position(call.End()).Line,
		})
		return true
	})
	slices.SortFunc(blocks, func(a, b engineBlock) int { return a.start - b.start })
	return blocks
}

// importIdent import 行在源码里的标识符（别名，无别名取包路径末段）。
func importIdent(spec *ast.ImportSpec, pkgPath string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return path.Base(pkgPath)
}

// identUsed 源文件里是否有以 name 为包名的限定引用（形如 name.X）。
func identUsed(file *ast.File, name string) bool {
	used := false
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == name {
				used = true
			}
		}
		return !used
	})
	return used
}

// importLines 这些包路径的 import 坐落在源文本的第几行（1 基，升序）。只认
// import 声明里的行：源文本别处出现与 import 路径相同的带引号内容（字符串
// 字面量）不是 import，不在其列。import 声明在文件头，删除文件靠后的注册块
// 不改变它们的行号。
func importLines(src string, pkgPaths []string) []int {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, EnginesRelPath, src, parser.ImportsOnly)
	if err != nil {
		return nil // 调用方已校验过源文本的语法，不会走到这里
	}
	var nums []int
	for _, spec := range file.Imports {
		pkgPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || !slices.Contains(pkgPaths, pkgPath) {
			continue
		}
		nums = append(nums, fset.Position(spec.Path.Pos()).Line)
	}
	slices.Sort(nums)
	return nums
}

// dropEmptyImportDecl import 声明的条目被删光时整个声明一并删除（不留空的
// import ()）。删除后两侧的空行只留一个。
func dropEmptyImportDecl(src string) string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, EnginesRelPath, src, parser.SkipObjectResolution)
	if err != nil {
		return src // 语法问题由调用方随后的格式化校验报出
	}
	var nums []int
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT || len(gen.Specs) > 0 {
			continue
		}
		for n := fset.Position(gen.Pos()).Line; n <= fset.Position(gen.End()).Line; n++ {
			nums = append(nums, n)
		}
	}
	if len(nums) == 0 {
		return src
	}
	return cutLines(src, nums)
}

// cutLines 从源文本删除给定行（1 基行号），并把删除处多出来的空行收掉：
// 删除处两侧都是空行时只留一个；删掉的是代码块的首条语句时不留块开头的
// 空行，删掉的是末条语句时不留块结尾的空行。
func cutLines(src string, nums []int) string {
	drop := make(map[int]bool, len(nums))
	for _, n := range nums {
		drop[n-1] = true
	}
	lines := strings.Split(src, "\n")
	kept := make([]string, 0, len(lines))
	removed := false
	for i, line := range lines {
		if drop[i] {
			removed = true
			continue
		}
		trimmed := strings.TrimSpace(line)
		if removed && len(kept) > 0 {
			prev := strings.TrimSpace(kept[len(kept)-1])
			switch {
			case trimmed == "" && (prev == "" || strings.HasSuffix(prev, "{")):
				removed = false
				continue
			case trimmed == "}" && prev == "":
				kept = kept[:len(kept)-1]
			}
		}
		removed = false
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// configFiles 引擎配置段所在的配置文件（相对仓根）——与追加配置段时的
// 清单一致。
var configFiles = []string{"storage/config/config.example.toml", DeployConfigRelPath}

// configRemoval 一个配置文件里删掉的引擎配置段。
type configRemoval struct {
	file     string   // 配置文件（相对仓根）
	sections []string // 实际删掉的段头（[consumer.<engine>]、[producer.<engine>]，按此序）
}

// removeConfigSections 从两份配置文件删除引擎的配置段（[consumer.<engine>]、
// [producer.<engine>] 及其下的子表），返回每个文件实际删掉的段（按 configFiles
// 的顺序）。文件不存在跳过；段后面的说明注释属于下一个段，保留；段删掉后
// 不留多余空行。
func removeConfigSections(repoRoot, engine string) ([]configRemoval, error) {
	var removed []configRemoval
	for _, rel := range configFiles {
		target := filepath.Join(repoRoot, filepath.FromSlash(rel))
		data, err := os.ReadFile(target)
		if err != nil {
			if os.IsNotExist(err) {
				continue // 存在才动
			}
			return removed, fmt.Errorf("读 %s 失败: %w", rel, err)
		}
		out, sections := removeTomlSections(string(data), engine)
		if len(sections) == 0 {
			continue
		}
		if err := os.WriteFile(target, []byte(out), 0o644); err != nil {
			return removed, fmt.Errorf("写 %s 失败: %w", rel, err)
		}
		removed = append(removed, configRemoval{file: rel, sections: sections})
	}
	return removed, nil
}

// describeConfigRemoval 配置段删除的报告正文（接在「配置段: 」之后），只写
// 实际删掉的段——两份配置文件里的引擎段不一定齐备，没删的段不写。各文件删掉
// 的段相同时合并成一句，不同时按文件分列。没有删除时返回空串。
func describeConfigRemoval(removed []configRemoval) string {
	if len(removed) == 0 {
		return ""
	}
	same := !slices.ContainsFunc(removed[1:], func(r configRemoval) bool {
		return !slices.Equal(r.sections, removed[0].sections)
	})
	parts := make([]string, 0, len(removed))
	for _, r := range removed {
		if same {
			parts = append(parts, r.file)
		} else {
			parts = append(parts, r.file+" 的 "+strings.Join(r.sections, "、")+" 段")
		}
	}
	if same {
		return "删除 " + strings.Join(parts, "、") + " 的 " + strings.Join(removed[0].sections, "、") + " 段"
	}
	return "删除 " + strings.Join(parts, "；")
}

// removeTomlSections 从配置文本删除引擎的两个配置段，返回新文本与实际删掉
// 的段头（[consumer.<engine>]、[producer.<engine>]，按此序；子表随所属的段
// 计）。段头可带行尾注释。
// 被删的段是文件最后一段内容时，文件以空行收尾：启用把配置段追加在文件尾时，
// 既有内容与追加段之间就是一个空行，按同样的约定收尾，启用再拆除一个来回
// 之后文件与启用前一致。
func removeTomlSections(src, engine string) (string, []string) {
	// engineHeader 配置行是否该引擎的段头（含子表），是则返回它所属的段
	engineHeader := func(line string) string {
		// 段头可带行尾注释（[consumer.kafka] # 说明），注释不计
		name := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		for _, side := range []string{"consumer", "producer"} {
			// 段头整行相等；子表按前缀（[consumer.kafka.ssl] 属于同一个引擎段）
			if name == "["+side+"."+engine+"]" || strings.HasPrefix(name, "["+side+"."+engine+".") {
				return "[" + side + "." + engine + "]"
			}
		}
		return ""
	}

	lines := strings.Split(src, "\n")
	var nums []int // 待删除的行（1 基，升序）
	removed := map[string]bool{}
	for i := 0; i < len(lines); i++ {
		section := engineHeader(lines[i])
		if section == "" {
			continue
		}
		removed[section] = true
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "[") {
			end++
		}
		// 段尾的空行与注释可能属于下一个段，退回到本段最后一个有内容的行
		last := end - 1
		for last > i && isFiller(lines[last]) {
			last--
		}
		for n := i; n <= last; n++ {
			nums = append(nums, n+1)
		}
		i = end - 1
	}
	if len(nums) == 0 {
		return src, nil
	}
	var sections []string
	for _, section := range []string{"[consumer." + engine + "]", "[producer." + engine + "]"} {
		if removed[section] {
			sections = append(sections, section)
		}
	}
	out := strings.TrimRight(cutLines(src, nums), "\n")
	if out == "" {
		return "", sections // 整份文件只有该引擎的配置段
	}
	if onlyBlanksAfter(lines, nums[len(nums)-1]) {
		return out + "\n\n", sections
	}
	return out + "\n", sections
}

// onlyBlanksAfter 源文本的第 last 行（1 基）之后是否只剩空白行。
func onlyBlanksAfter(lines []string, last int) bool {
	for _, line := range lines[last:] {
		if strings.TrimSpace(line) != "" {
			return false
		}
	}
	return true
}

// isFiller 空行或注释行。
func isFiller(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "" || strings.HasPrefix(trimmed, "#")
}
