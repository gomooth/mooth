package genapi

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/anchor"
	"github.com/gomooth/mooth/internal/importfmt"
	"github.com/gomooth/mooth/internal/newmod"
)

// ecodeNewCodeRe ecode 文件中 xcode 构造调用的字面量码号（NewWithMessage 与
// NewWithHTTPStatus 首参即码——account vars.go 先例；非字面量（变量间接）不匹配）。
var ecodeNewCodeRe = regexp.MustCompile(`(?:NewWithMessage|NewWithHTTPStatus)\(\s*(\d+)`)

// ecodeSplitCallLineRe 拆行书写的构造调用行：行尾是开括号、码号在下一行
// （var 块内的多行声明）。只用于插入定位；码号提取仍按同行字面量。
var ecodeSplitCallLineRe = regexp.MustCompile(`(?:NewWithMessage|NewWithHTTPStatus)\(\s*$`)

// ecodeNoteAnchor ecode.go 的 NOTE 锚（newmod ecode.go.tmpl 产物自带；模块业务
// 错误码区的标记——缺失即视为文件结构不明，不自动追加）。
const ecodeNoteAnchor = "// NOTE: 模块业务错误码"

// appendDomainEcode gen-api ecode 联动之码侧：在模块
// modules/<m>/internal/ecode/ecode.go 追加域 NotFound 码，
// 返回该码号（langs 词条插入消费）。
//
// 码表与幂等扫描覆盖 internal/ecode/*.go 全目录（与 archtest 词条守护同口径
// ——旁文件加码时码号分配同样看全）；追加只落主文件
// ecode.go，位置在最后一条字面量错误码声明之后（文件内码号自上而下按分配
// 顺序递增），主文件没有字面量错误码时落 NOTE 锚块之后。
//
// 幂等：目录内任一文件的非注释行含 <title>NotFound 标识符即零改动——同行可提
// 字面量码号则返回之（覆盖场景重跑安全）；非字面量形态（变量间接等）报错指路，
// 绝不追加重复声明。锚缺失 / 主文件缺失 / 码表无字面量均报错指路，绝不猜——与
// ecode 号段分配同一哲学。改写经 imports.Process（goimports 口径，
// mount.go 同款）规范化后落盘，失败拒写。
func appendDomainEcode(projectRoot, module, title string) (int, error) {
	path := filepath.Join(projectRoot, "modules", module, "internal", "ecode", "ecode.go")
	src, err := os.ReadFile(path)
	if err != nil {
		// 目录存在而主文件缺失（手删场景）：旁文件码表是权威（max 推导基线），
		// 连带创建会无视旁文件写出撞码——报错指路手工补建，不 scaffold
		if os.IsNotExist(err) {
			if _, derr := os.Stat(filepath.Dir(path)); derr == nil {
				return 0, fmt.Errorf("读取 %s 失败（internal/ecode 目录存在而主文件缺失——手删场景请手工补建 ecode.go 或恢复后重跑）: %w", path, err)
			}
			// 整目录缺失：无码模块（手写无表域，如模板仓 system）首次 gen-api——
			// 按 README 号段声明连带创建最小骨架（锚+段首域码），而非报错指路
			// 手工补建；README 无声明仍 fail loud（号段是分配权威，无声明不猜）
			return scaffoldEcodeFile(projectRoot, module, title, path)
		}
		return 0, fmt.Errorf("读取 %s 失败（new-module 产物应含 ecode.go；手删过的模块请手工补建或手工加码）: %w", path, err)
	}
	orig := string(src)

	// 全目录扫描：internal/ecode/*.go 的代码行（主文件在前，旁文件按名序）
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.go"))
	if err != nil {
		return 0, fmt.Errorf("扫描 %s 失败: %w", filepath.Dir(path), err)
	}
	var codeLines []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return 0, fmt.Errorf("读取 %s 失败: %w", f, err)
		}
		codeLines = append(codeLines, splitCodeLines(string(data))...)
	}

	// 幂等检测（标识符存在性先行，与码号提取分两步）：
	// 非注释行含 <title>NotFound 即视为已存在（跳注释行，containsMountedLine
	// 同款判据——防注释示例误报）；已存在且同行可提字面量码号 → 返回既有码号；
	// 已存在但提不出（变量间接/无同行构造）→ 报错指路，绝不追加重复声明后报成功
	for _, line := range codeLines {
		if !containsIdent(line, title+"NotFound") {
			continue
		}
		m := ecodeNewCodeRe.FindStringSubmatch(line)
		if m == nil {
			return 0, fmt.Errorf("%s 已存在但为非字面量形态（无法提取码号联动词条），拒绝追加；请保持 xcode.NewWithMessage(N, ...) 字面量形态后重跑，或手工登记模块 langs/ 词条", title+"NotFound")
		}
		code, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, fmt.Errorf("%s 已存在但码号解析失败（请保持 NewWithMessage(N, ...) 字面量形态）: %w", title+"NotFound", err)
		}
		fmt.Printf("ecode 已含 %s（%d），跳过追加: %s\n", title+"NotFound", code, relativePath(path))
		return code, nil
	}

	// 码号分配：扫全目录非注释行字面量码取 max+1（不猜号段，从现状推导）
	maxCode := 0
	for _, line := range codeLines {
		if m := ecodeNewCodeRe.FindStringSubmatch(line); m != nil {
			if c, err := strconv.Atoi(m[1]); err == nil && c > maxCode {
				maxCode = c
			}
		}
	}
	if maxCode == 0 {
		return 0, fmt.Errorf("%s 无字面量错误码（xcode.NewWithMessage(N, ...) 形态），无法推导下一码号（不猜）；请手工在 NOTE 锚后加 %s 码后再重跑", filepath.Dir(path), title+"NotFound")
	}
	next := maxCode + 1

	// 插入位置：主文件最后一条字面量错误码声明之后——文件内码号自上而下按分配
	// 顺序递增；主文件没有字面量错误码（码都在旁文件）时落 NOTE 锚块之后。
	// NOTE 锚是模块业务错误码区的标记，缺失即报错指路（不猜文件结构）
	block := fmt.Sprintf("var %sNotFound = xcode.NewWithMessage(%d, %q)", title, next, "记录不存在")
	if anchor.LineIndex(strings.Split(orig, "\n"), ecodeNoteAnchor) < 0 {
		return 0, fmt.Errorf("%s 缺少锚 %q，须手工加码（在锚注释后加 %s，并同步登记模块 langs/ 词条后再重跑）",
			path, ecodeNoteAnchor, block)
	}
	mounted, ok := insertAfterLastCodeDecl(orig, block)
	if !ok {
		mounted, _ = insertAfterNoteBlock(orig, block, ecodeNoteAnchor)
	}

	// goimports 规范化：改写的可能是用户手改过的既有文件（mount.go 同款正则）
	processed, err := importfmt.Process(path, []byte(mounted))
	if err != nil {
		return 0, fmt.Errorf("%s 改写后规范化失败（校验拒写，未落盘）: %w", path, err)
	}
	if err := os.WriteFile(path, processed, 0o644); err != nil {
		return 0, fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	fmt.Printf("ecode 已追加 %s（%d）: %s\n", title+"NotFound", next, relativePath(path))
	return next, nil
}

// scaffoldEcodeFile ecode.go 缺失时连带创建最小骨架（无码模块首跑 gen-api）：
// 段号取模块 README 的 `ecode: NNxxx` 声明（newmod.ParseEcodeSegment 单一权威），
// 首个域码 = 段首（NN001，即 NN*1000+1）。锚形态与 newmod ecode.go.tmpl 产物
// 同构（NOTE 锚带段后缀）。README 无声明报错指路，不落任何文件（不猜号段）。
func scaffoldEcodeFile(projectRoot, module, title, path string) (int, error) {
	readme, err := os.ReadFile(filepath.Join(projectRoot, "modules", module, "README.md"))
	if err != nil {
		return 0, fmt.Errorf("模块 %s 无 internal/ecode/ecode.go 且读不到 README（%w）——无法连带创建错误码骨架；请先在 README 首部补 `ecode: NNxxx` 号段声明后重跑", module, err)
	}
	seg, ok := newmod.ParseEcodeSegment(string(readme))
	if !ok {
		return 0, fmt.Errorf("模块 %s 的 README 缺少 ecode 号段声明（首部 `ecode: NNxxx`（两位模块序号）），无法连带创建错误码骨架；请补声明后重跑", module)
	}
	// 跨模块段唯一性对拍（号段必须全仓唯一——与 new-module 分配同权威）：
	// 同段双声明静默撞码会导致词条运行期跨模块交叉污染，fail loud
	owner, derr := newmod.DeclaredSegmentOwner(filepath.Join(projectRoot, "modules"), seg)
	if derr != nil {
		return 0, fmt.Errorf("号段声明对拍失败（%w）；请修正各模块 README 的 ecode 号段声明后重跑", derr)
	}
	if owner != "" && owner != module {
		return 0, fmt.Errorf("模块 %s 声明的 ecode 号段 %dxxx 已被模块 %s 声明占用（同段双声明），无法连带创建错误码骨架；请修正 README 号段声明后重跑", module, seg, owner)
	}
	first := seg*1000 + 1

	scaffold := fmt.Sprintf(`// Package ecode %s 模块私有错误码（gen-api 连带创建；号段 %dxxx）。
// 通用 3xxx/4xxx 见 shared/ecode；本模块码从 %d 起递增。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（%dxxx 段，文案登记进模块 langs/）
var %sNotFound = xcode.NewWithMessage(%d, "记录不存在")
`, module, seg, first, seg, title, first)

	processed, err := importfmt.Process(path, []byte(scaffold))
	if err != nil {
		return 0, fmt.Errorf("骨架 %s 规范化失败（校验拒写，未落盘）: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, fmt.Errorf("创建 %s 失败: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, processed, 0o644); err != nil {
		return 0, fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	fmt.Printf("ecode 骨架已连带创建 %s（%sNotFound %d，段 %dxxx）\n", relativePath(path), title, first, seg)
	return first, nil
}

// insertAfterLastCodeDecl 在 src 最后一条字面量错误码声明之后插入 block（新码
// 落在码表末尾，文件内码号自上而下按分配顺序递增）。声明跨多行时整条跨过：
// var 块内的条目到收尾括号为止（收尾括号须无缩进——块内跨行调用的收尾括号
// 有缩进，不得当作块尾），顶层声明跨过换行续写的行。src 没有字面量错误码时
// 返回 ok=false。
func insertAfterLastCodeDecl(src, block string) (string, bool) {
	lines := strings.Split(src, "\n")
	last := -1
	for i, line := range lines {
		if isCodeDeclLine(line) {
			last = i
		}
	}
	if last < 0 {
		return "", false
	}
	at := last + 1
	if isIndentedLine(lines[last]) {
		for at < len(lines) && (isIndentedLine(lines[at]) || strings.TrimSpace(lines[at]) != ")") {
			at++
		}
		if at < len(lines) {
			at++
		}
	}
	for at < len(lines) && isIndentedLine(lines[at]) {
		at++
	}
	// 顶层拆行声明：续行跳过后还有顶格的收尾括号，也要跨过——否则新码插进
	// 调用内部，importfmt 校验拒写时域文件已部分落盘。
	if at < len(lines) && strings.TrimSpace(lines[at]) == ")" {
		at++
	}
	return strings.Join(insertBlockAt(lines, at, block), "\n"), true
}

// isCodeDeclLine 是否为码声明行（插入定位用）：非注释行内出现字面量码号的
// 构造调用，或行尾开括号、码号在下行的拆行形态。
func isCodeDeclLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed != "" && !strings.HasPrefix(trimmed, "//") &&
		(ecodeNewCodeRe.MatchString(line) || ecodeSplitCallLineRe.MatchString(line))
}

// isIndentedLine 行首为空白（var 块内的条目、换行续写的行）。
func isIndentedLine(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// splitCodeLines 按行拆分，剔除空行与注释行（码表与幂等扫描只认代码行）。
func splitCodeLines(src string) []string {
	var lines []string
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// containsIdent 行内含标识符（轻量包含即可——幂等判据是防重复追加，
// 注释行已剔除，误报面仅剩字符串字面量，可忽略）。
func containsIdent(line, ident string) bool {
	return strings.Contains(line, ident)
}
