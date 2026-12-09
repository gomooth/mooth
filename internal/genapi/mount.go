package genapi

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/anchor"
	"github.com/gomooth/mooth/internal/importfmt"
	"github.com/gomooth/mooth/internal/newmod"
)

// faceShellAnchor 面壳域组合锚（face_http.go.tmpl 产物自带；语义为「域 Register
// 在此组合」——新域调用插在锚注释块之后，先例见 docs/gen-api.md 挂载示例）。
const faceShellAnchor = "// NOTE: 域 Register 在此组合"

// mountDomain A2：gen-api 域产物落盘后自动挂载面壳——import 追加与 Register
// 调用插入，改写后经 imports.Process 规范化（goimports 口径，与 make fmt/CI gate
// 同构）。幂等：已挂载跳过（覆盖场景重跑安全）；锚缺失 / 同包名冲突报错指路，
// 绝不猜——与 ecode 号段分配同一哲学。
// 默认挂受保护组 protected（fail-secure），public=true 挂裸
// router；V4 形态面壳（无 protected 声明）触发升级门禁——硬报错不静默降级
// （与门禁 uniform：--public 同样适用）。
func mountDomain(projectRoot, module, faceDir, domain string, public bool) error {
	shellPath := filepath.Join(projectRoot, "modules", module, faceDir, "main.go")
	src, err := os.ReadFile(shellPath)
	if err != nil {
		// 面壳存在性由 GenerateAPI 前置校验；此处兜底读失败
		return fmt.Errorf("读取面壳失败 %s: %w", shellPath, err)
	}
	orig := string(src)

	importPath := "server-api/modules/" + module + "/" + faceDir + "/" + domain

	// 同包名冲突：面壳已 import 同包名的其他路径——不猜别名（猜别名会静默改变
	// 挂载语义；罕见场景且手工可解）。只扫合法 import 行（注释/字符串里的引号
	// 路径不误报）
	if hasPackageNameConflict(orig, domain, importPath) {
		return fmt.Errorf("面壳 %s 包名冲突：已 import 同包名 %s 的其他路径，须手工别名挂载（import 别名后调用 <别名>.Register(router)）", relativePath(shellPath), domain)
	}

	// 绑定名：同路径已 import（用户起过别名）→ 用其绑定名；否则域名为默认名
	binding := domain
	imported := false
	if b, found := extractImportBinding(orig, importPath); found {
		binding = b
		imported = true
	}

	// 已挂载检测：非注释行含 <绑定名>.Register(（注释行跳过——fresh 面壳带
	// // user.Register(router) 注释示例，engineenable containsLineMark 先例）
	if containsMountedLine(orig, binding+".Register(") {
		if public {
			// 已挂载的域不改挂公开组（挂载形态以首次为准）：--public 不静默失效
			fmt.Printf("⚠️ --public 未生效：%s 已挂载到面壳 %s，重跑不改挂公开组；需要公开访问请手工调整该文件中的挂载\n", domain, relativePath(shellPath))
		} else {
			fmt.Printf("已挂载，跳过面壳改写: %s\n", relativePath(shellPath))
		}
		return nil
	}

	// V6 门禁：面壳须含 public := 与 protected := 双组声明（缺 public = V5 形态、
	// 两者俱缺 = V4 形态）。硬报错指路升级，绝不静默改挂裸 router（裸奔降级
	// 违反 fail-secure）；门禁与 --public 无关（面壳形态检测 uniform）。
	// 升级三行示例 + new-module 对照；guard 调用串与 facepath 端口名均经
	// newmod 单一权威（GuardCall / PortNameByFaceDir——示例须是可粘贴的完整
	// 正确行）；已手写组但重命名了组变量的，指路手工挂载不逼改名（改自 5）。
	if !hasGroupDecl(orig, "public") || !hasGroupDecl(orig, "protected") {
		port := newmod.PortNameByFaceDir(faceDir)
		return fmt.Errorf("面壳 %s 为旧形态（public := / protected := 双组声明不完整），拒绝自动挂载。升级三行：\n\timport \"server-api/shared/facepath\"\n\tpublic := router.Group(facepath.Prefix(%q, %q))\n\tprotected := router.Group(facepath.Prefix(%q, %q), %s...)\n（或重跑 mooth new-module 对照新形态产物；若你已手写组但重命名了变量，手工挂载即可：import 域包 + <域>.Register(你的组变量)）",
			relativePath(shellPath), port, module, port, module, newmod.GuardCall(faceDir))
	}

	// 挂载目标：默认受保护组 protected（fail-secure）；--public 显式挂公开组
	// public（模块命名空间下、无 guard——公开端点同持模块段，不再挂裸 router）
	target := "protected"
	if public {
		target = "public"
	}

	// import 追加：在首个 import 声明前插入独立 decl——单行/块形态同一处理，
	// imports.Process 随后合并为分组排序的块（同路径已存在则跳过）
	mounted := orig
	if !imported {
		mounted = appendImportDecl(orig, importPath)
	}

	// 调用插入：锚注释块之后（跳过锚后的连续注释/空行，插在首个代码行前）
	mounted, ok := insertAfterNoteBlock(mounted, "\t"+binding+".Register("+target+")", faceShellAnchor)
	if !ok {
		return fmt.Errorf("面壳 %s 缺少锚 %q，须手工挂载两行：\n\timport %q\n\t%s.Register(%s)\n（锚由 mooth new-module 产物自带，被手改删除后不再自动插入）",
			relativePath(shellPath), faceShellAnchor, importPath, domain, target)
	}

	// 占位清理（改自 4）：挂载后 <target> 组已有真实使用者，模板自带的
	// `_ = <target>` 占位行删除；另一组占位仍在则保留（删了会编译红），
	// 两组占位全消解时「空组占位引用」注释行一并删除——清理责任不留用户。
	// 措辞被手改的占位删不掉也无害（冗余但合法，幂等安全）。
	mounted = removeGroupPlaceholder(mounted, target)

	// goimports 规范化：合并 import decl、分组排序——改写的是用户可能手改过的
	// 既有文件，形态无法靠模板保证，goimports 是该场景唯一正则（A2 范围）
	processed, err := importfmt.Process(shellPath, []byte(mounted))
	if err != nil {
		return fmt.Errorf("面壳 %s 改写后规范化失败（校验拒写，未落盘）: %w", shellPath, err)
	}

	if err := os.WriteFile(shellPath, processed, 0o644); err != nil {
		return fmt.Errorf("写入面壳失败 %s: %w", shellPath, err)
	}
	fmt.Printf("已挂载面壳: %s\n", relativePath(shellPath))
	return nil
}

// hasGroupDecl 非注释行以 <name> := 前缀（V6 面壳组声明——public/protected
// 双组由模板自带；缺失即旧形态）。
func hasGroupDecl(src, name string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.HasPrefix(trimmed, name+" :=") {
			return true
		}
	}
	return false
}

// containsMountedLine 非注释行含 mark 即已挂载（注释行跳过——含模板自带的
// 注释示例行）。
func containsMountedLine(src, mark string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(line, mark) {
			return true
		}
	}
	return false
}

// hasPackageNameConflict 合法 import 行中存在路径尾段为 /<domain>（或裸 <domain>）
// 但路径不是目标路径——同包名不同路径，追加会产生重复包名。只扫 import 行：
// 注释与函数体字符串里的引号路径不误报。
func hasPackageNameConflict(src, domain, targetPath string) bool {
	for _, line := range strings.Split(src, "\n") {
		_, p, ok := parseImportLine(line)
		if !ok {
			continue
		}
		if p != targetPath && (strings.HasSuffix(p, "/"+domain) || p == domain) {
			return true
		}
	}
	return false
}

// extractImportBinding 同路径 import 已存在时返回绑定名（显式别名或路径尾段
// =默认包名）——用户起过别名时，插入的调用必须用绑定名（域名可能未定义）。
func extractImportBinding(src, importPath string) (string, bool) {
	for _, line := range strings.Split(src, "\n") {
		alias, p, ok := parseImportLine(line)
		if !ok || p != importPath {
			continue
		}
		if alias != "" {
			return alias, true
		}
		if i := strings.LastIndex(p, "/"); i >= 0 {
			return p[i+1:], true
		}
		return p, true
	}
	return "", false
}

// parseImportLine 解析合法 import 行：单行 decl（import "p" / import a "p"）、
// 块内路径行（"p"）与别名行（a "p"）。注释行、函数体字符串行、块首尾行
// （import ( 与 )）返回 ok=false。
func parseImportLine(line string) (alias, path string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "//") || trimmed == "import (" || trimmed == ")" {
		return "", "", false
	}
	s := trimmed
	if strings.HasPrefix(s, "import ") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "import "))
	}
	if i := strings.Index(s, "//"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return "", "", false
	}
	// 纯路径行："p"
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		p := s[1 : len(s)-1]
		if p != "" && !strings.Contains(p, `"`) {
			return "", p, true
		}
		return "", "", false
	}
	// 别名行：a "p"
	fields := strings.Fields(s)
	if len(fields) == 2 && strings.HasPrefix(fields[1], `"`) && strings.HasSuffix(fields[1], `"`) {
		p := fields[1][1 : len(fields[1])-1]
		if p != "" && isIdent(fields[0]) {
			return fields[0], p, true
		}
	}
	return "", "", false
}

// isIdent 轻量标识符判定（别名合法性）。
func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// appendImportDecl 在首个 import 声明前插入独立 import decl（同路径已存在则原样
// 返回）。imports.Process 将相邻 decl 合并为分组排序的块。
func appendImportDecl(src, importPath string) string {
	if strings.Contains(src, `"`+importPath+`"`) {
		return src
	}
	decl := "import " + strconv.Quote(importPath) + "\n"
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "import ") || trimmed == "import (" {
			out := make([]string, 0, len(lines)+1)
			out = append(out, lines[:i]...)
			out = append(out, strings.TrimRight(decl, "\n"))
			out = append(out, lines[i:]...)
			return strings.Join(out, "\n")
		}
	}
	// 理论不可达：面壳必带 import（模板产物）；兜底落文件尾
	return strings.TrimRight(src, "\n") + "\n\n" + strings.TrimRight(decl, "\n") + "\n"
}

// insertAfterNoteBlock 在锚行之后的连续注释/空行块之后插入 block。锚缺失返回
// ok=false。
func insertAfterNoteBlock(src, block, anchorPrefix string) (string, bool) {
	lines := strings.Split(src, "\n")
	idx := anchor.LineIndex(lines, anchorPrefix)
	if idx < 0 {
		return "", false
	}
	i := idx + 1
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			i++
			continue
		}
		break
	}
	return strings.Join(insertBlockAt(lines, i, block), "\n"), true
}

// insertBlockAt 在 lines[at] 之前插入 block（块前留一空行、块后与紧随的非空行间
// 留一空行——gofmt 稳定），at 起的行原样后移。
func insertBlockAt(lines []string, at int, block string) []string {
	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines)+2)
	out = append(out, lines[:at]...)
	if at > 0 && strings.TrimSpace(lines[at-1]) != "" {
		out = append(out, "")
	}
	out = append(out, blockLines...)
	if at < len(lines) && strings.TrimSpace(lines[at]) != "" {
		out = append(out, "")
	}
	return append(out, lines[at:]...)
}

// removeGroupPlaceholder 删除面壳模板自带的 `_ = <groupVar>` 占位行；两组
// 占位全部消解后「空组占位引用」注释行一并删除（另一组占位仍在时注释保留
// ——它仍描述在用占位）。精确匹配模板逐字形态——手改措辞删不掉也无害
// （冗余但合法，幂等安全）。
func removeGroupPlaceholder(src, groupVar string) string {
	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "_ = "+groupVar {
			continue
		}
		out = append(out, line)
	}
	remaining := strings.Join(out, "\n")
	if !strings.Contains(remaining, "_ = public") && !strings.Contains(remaining, "_ = protected") {
		var out2 []string
		for _, line := range out {
			if strings.Contains(line, "空组占位引用") {
				continue
			}
			out2 = append(out2, line)
		}
		return strings.Join(out2, "\n")
	}
	return remaining
}
