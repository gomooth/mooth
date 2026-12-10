package upmod

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
)

// BreakingChanges 破坏闸对拍：旧版（装时基线）模型快照 vs 新版模型快照。
// 快照键是结构体名（与模型文件怎么拆无关）。破坏判据（宁严勿松——误报
// 成本=走人工路径，漏报成本=运行时数据错位）：
//   - 结构体或字段被删除/改名
//   - 字段 Go 类型变化；列名（column）改变；列类型（type）出现/消失或
//     基础类型名改变（加宽不算破坏——长度按 size 同判）
//   - 长度缩小、长度限定增删；既有列新增 not null（约束移除同样按破坏处理）
//   - 其余 gorm 关键字（primaryKey、autoIncrement 等）任何差异按破坏兜底
//
// 非破坏性（进报告清单）：新增结构体/字段；列注释文案；索引增减；默认值；
// 列类型与长度加宽。返回人读中文行；breaking 空切片=无破坏，可放行升级。
func BreakingChanges(base, target addmod.ModelSnapshot) (breaking, nonBreaking []string) {
	for _, name := range sortedStructs(base) {
		targetFields, ok := target[name]
		if !ok {
			breaking = append(breaking, fmt.Sprintf("结构体 %s 被删除或改名", name))
			continue
		}
		for _, f := range base[name] {
			t, ok := findField(targetFields, f.Name)
			if !ok {
				breaking = append(breaking, fmt.Sprintf("%s.%s 字段被删除或改名", name, f.Name))
				continue
			}
			if t.Type != f.Type {
				breaking = append(breaking, fmt.Sprintf("%s.%s 字段类型 %s → %s", name, f.Name, f.Type, t.Type))
			}
			if br, note := classifyTagChange(f.Tag, t.Tag); br {
				breaking = append(breaking, fmt.Sprintf("%s.%s %s", name, f.Name, note))
			} else if note != "" {
				nonBreaking = append(nonBreaking, fmt.Sprintf("%s.%s %s", name, f.Name, note))
			}
		}
		for _, t := range target[name] {
			if _, ok := findField(base[name], t.Name); !ok {
				nonBreaking = append(nonBreaking, fmt.Sprintf("%s.%s 字段新增", name, t.Name))
			}
		}
	}
	for _, name := range sortedStructs(target) {
		if _, ok := base[name]; !ok {
			nonBreaking = append(nonBreaking, fmt.Sprintf("结构体 %s 新增", name))
		}
	}
	return breaking, nonBreaking
}

// BreakingEnums 枚举取值闸：取值被删除或枚举类型被删即破坏；新增取值与
// 新增枚举类型放行（AutoMigrate 不受影响，词条按需补）。
func BreakingEnums(base, target map[string][]string) []string {
	var breaking []string
	for _, typeName := range sortedStrings(enumTypeKeys(base)) {
		targetVals, ok := target[typeName]
		if !ok {
			breaking = append(breaking, fmt.Sprintf("枚举类型 %s 被删除（%d 个取值）", typeName, len(base[typeName])))
			continue
		}
		for _, val := range base[typeName] {
			if !containsString(targetVals, val) {
				breaking = append(breaking, fmt.Sprintf("枚举 %s 取值 %s 被删除", typeName, val))
			}
		}
	}
	return breaking
}

// BreakingCodes 错误码闸：错误码被删除或数值改变即破坏；新增码放行
// （数值是词条键与调用契约，静默改值会让已发调用方对错码）。
func BreakingCodes(base, target map[string]string) []string {
	var breaking []string
	for _, name := range sortedStrings(codeNameKeys(base)) {
		newVal, ok := target[name]
		if !ok {
			breaking = append(breaking, fmt.Sprintf("错误码 %s 被删除", name))
			continue
		}
		if newVal != base[name] {
			breaking = append(breaking, fmt.Sprintf("错误码 %s 数值 %s → %s", name, base[name], newVal))
		}
	}
	return breaking
}

// BreakingRoutes 路由闸：同一「动词+路径」注册在新版出现次数少于装时基线
// （删除或改动）即破坏——路径与动词是调用方契约，同一路径下删单个动词、
// 多个面里删单个面的注册都算；新版多出来的注册放行（不影响既有调用方），
// 进非破坏性清单。
func BreakingRoutes(base, target []string) (breaking, nonBreaking []string) {
	baseCount := map[string]int{}
	for _, r := range base {
		baseCount[r]++
	}
	targetCount := map[string]int{}
	for _, r := range target {
		targetCount[r]++
	}
	for _, r := range sortedStrings(countKeys(baseCount)) {
		if targetCount[r] < baseCount[r] {
			breaking = append(breaking, fmt.Sprintf("路由注册 %s 被删除或改动", r))
		}
	}
	for _, r := range sortedStrings(countKeys(targetCount)) {
		if targetCount[r] > baseCount[r] {
			nonBreaking = append(nonBreaking, fmt.Sprintf("路由注册 %s 新增", r))
		}
	}
	return breaking, nonBreaking
}

// countKeys 计数表的键清单。
func countKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// nonBreakingTagKeys 差异不算破坏的 gorm 关键字：注释文案、默认值、索引
// 增减不动列语义与数据，随升级生效即可（键名统一大写，与解析口径一致）。
var nonBreakingTagKeys = map[string]string{
	"COMMENT":     "列注释变更",
	"DEFAULT":     "默认值变更",
	"INDEX":       "索引变更",
	"UNIQUEINDEX": "唯一索引变更",
}

// classifyTagChange gorm 标签分类判定：按关键字（column、type、size、
// not null、index/uniqueIndex、comment、default 等）逐项比较，不整串比较。
// 存在破坏性关键字差异 → breaking；只有非破坏关键字差异 → note 为人读行；
// gorm 段之外的变化（如 json tag）与零差异都返回 (false, "")。
// 非常规字面量（无法按关键字解析）整串兜底按破坏处理——宁严勿松。
func classifyTagChange(oldTag, newTag string) (breaking bool, note string) {
	if oldTag == newTag {
		return false, ""
	}
	oldKw, oldOK := parseGormKeywords(oldTag)
	newKw, newOK := parseGormKeywords(newTag)
	if !oldOK || !newOK {
		return true, "字段 tag 变化（无法按关键字解析，按破坏处理）"
	}
	var breakingNotes, nonBreakingNotes []string
	for _, k := range mergedKeywords(oldKw, newKw) {
		ov, okOld := oldKw[k]
		nv, okNew := newKw[k]
		if okOld == okNew && ov == nv {
			continue
		}
		if label, ok := nonBreakingTagKeys[k]; ok {
			nonBreakingNotes = append(nonBreakingNotes, label)
			continue
		}
		switch k {
		case "COLUMN":
			breakingNotes = append(breakingNotes, kwChange("列名", ov, nv, okOld, okNew))
		case "TYPE":
			if br, typeNote := classifyTypeChange(ov, nv, okOld, okNew); br {
				breakingNotes = append(breakingNotes, typeNote)
			} else {
				nonBreakingNotes = append(nonBreakingNotes, typeNote)
			}
		case "SIZE":
			if br, sizeNote := classifySizeChange(ov, nv, okOld, okNew); br {
				breakingNotes = append(breakingNotes, sizeNote)
			} else {
				nonBreakingNotes = append(nonBreakingNotes, sizeNote)
			}
		case "NOT NULL":
			if okNew && !okOld {
				breakingNotes = append(breakingNotes, "既有列新增 not null")
			} else {
				breakingNotes = append(breakingNotes, "not null 约束移除")
			}
		default:
			// primaryKey、autoIncrement 等其余关键字：任何差异按破坏兜底
			breakingNotes = append(breakingNotes, kwChange(k, ov, nv, okOld, okNew))
		}
	}
	if len(breakingNotes) > 0 {
		return true, strings.Join(breakingNotes, "；")
	}
	if len(nonBreakingNotes) > 0 {
		return false, strings.Join(dedupeStrings(nonBreakingNotes), "；")
	}
	return false, "" // 仅 gorm 段之外变化（如 json tag）——非库语义，不报
}

// classifyTypeChange 列类型（type）判定：出现/消失是破坏（有无列类型约束
// 的变化）；基础类型名改变（varchar→text）是破坏；括号内长度沿用 size 的
// 判据——缩小=破坏，加宽=非破坏（加宽只放宽约束，AutoMigrate 改写列 DDL
// 不丢数据）。
func classifyTypeChange(ov, nv string, okOld, okNew bool) (bool, string) {
	switch {
	case !okOld:
		return true, fmt.Sprintf("新增列类型 %s", nv)
	case !okNew:
		return true, fmt.Sprintf("列类型移除（原 %s）", ov)
	}
	oldBase, oldArg := splitTypeArg(ov)
	newBase, newArg := splitTypeArg(nv)
	if oldBase != newBase {
		return true, fmt.Sprintf("列类型 %s → %s", ov, nv)
	}
	if oldArg == newArg {
		return false, ""
	}
	if br, sizeNote := classifySizeChange(oldArg, newArg, true, true); br {
		return true, fmt.Sprintf("列类型 %s → %s（%s）", ov, nv, sizeNote)
	} else if sizeNote != "" {
		return false, fmt.Sprintf("列类型 %s → %s（%s）", ov, nv, sizeNote)
	}
	return false, ""
}

// splitTypeArg 列类型文本拆基础类型名与括号内参数（varchar(64) → varchar、
// 64；decimal(10,2) → decimal、10,2；无括号参数为空串）。
func splitTypeArg(t string) (base, args string) {
	i := strings.IndexByte(t, '(')
	if i < 0 {
		return t, ""
	}
	return t[:i], strings.TrimSuffix(t[i+1:], ")")
}

// classifySizeChange 长度（size）判定：缩小=破坏、扩大=非破坏、限定增删
// 按破坏处理（改写列 DDL 形态）；非数值文本差异按破坏兜底。
func classifySizeChange(ov, nv string, okOld, okNew bool) (bool, string) {
	switch {
	case !okOld:
		return true, fmt.Sprintf("新增长度限定 %s", nv)
	case !okNew:
		return true, "长度限定移除"
	}
	oldN, e1 := strconv.Atoi(ov)
	newN, e2 := strconv.Atoi(nv)
	if e1 != nil || e2 != nil {
		return ov != nv, fmt.Sprintf("长度 %s → %s", ov, nv)
	}
	switch {
	case newN < oldN:
		return true, fmt.Sprintf("长度缩小 %d → %d", oldN, newN)
	case newN > oldN:
		return false, fmt.Sprintf("长度扩大 %d → %d", oldN, newN)
	default:
		return false, ""
	}
}

// kwChange 关键字差异描述（裸标记值为空串——出现/消失同样入行）。
func kwChange(label, ov, nv string, okOld, okNew bool) string {
	switch {
	case !okOld && nv == "":
		return fmt.Sprintf("新增 %s 标记", label)
	case !okOld:
		return fmt.Sprintf("新增 %s %s", label, nv)
	case !okNew && ov == "":
		return fmt.Sprintf("%s 标记移除", label)
	case !okNew:
		return fmt.Sprintf("%s 移除（原 %s）", label, ov)
	default:
		return fmt.Sprintf("%s %s → %s", label, ov, nv)
	}
}

// parseGormKeywords 解析 tag 规范形为 gorm 关键字 → 值（裸标记值为空串）。
// 与 gorm 的 ParseTagSetting 同口径：关键字统一转大写后比较（not null 与
// NOT NULL 同键）；值里的 `\;` 不切开（段尾反斜杠与下一段合并）。空串=无
// tag（等价无 gorm 关键字）；gorm 键存在但值不是 gorm:" 引号形态（如
// gorm:primaryKey 少引号，go vet 会告警）返回 ok=false——关键字读不出来，
// 差异按不可解析兜底报破坏。
func parseGormKeywords(tag string) (map[string]string, bool) {
	if tag == "" {
		return map[string]string{}, true
	}
	unquoted, err := strconv.Unquote(tag)
	if err != nil {
		return nil, false
	}
	gormVal, ok := gormTagValue(unquoted)
	if !ok {
		return nil, false
	}
	if gormVal == "" {
		return map[string]string{}, true // gorm:"" 空段或无 gorm 段
	}
	kws := map[string]string{}
	for _, part := range splitGormSetting(gormVal) {
		values := strings.Split(part, ":")
		k := strings.TrimSpace(strings.ToUpper(values[0]))
		if k == "" {
			continue
		}
		if len(values) >= 2 {
			kws[k] = strings.TrimSpace(strings.Join(values[1:], ":"))
		} else {
			kws[k] = ""
		}
	}
	return kws, true
}

// gormTagValue 提取 tag 文本里 gorm 键的值（gorm:"..." 引号内原文）。
// 自行扫描而不走 reflect.StructTag.Get：gorm 值允许 `\;` 转义（如默认值里
// 带分号），其中的 `\;` 不是合法 Go 转义，reflect.Get 会整键读失败返回空。
// 键存在但值缺引号包裹（如 gorm:primaryKey）返回 ok=false。
func gormTagValue(tag string) (val string, ok bool) {
	i := gormKeyIndex(tag)
	if i < 0 {
		return "", true // 无 gorm 段
	}
	rest := tag[i+len("gorm:"):]
	j := 0
	for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
		j++
	}
	if j >= len(rest) || rest[j] != '"' {
		return "", false // 值缺引号包裹（坏标签）
	}
	j++
	var sb strings.Builder
	for j < len(rest) {
		c := rest[j]
		if c == '\\' && j+1 < len(rest) {
			sb.WriteByte(c) // 值内的转义保留原文，切分阶段再按 gorm 规则合并
			sb.WriteByte(rest[j+1])
			j += 2
			continue
		}
		if c == '"' {
			return sb.String(), true
		}
		sb.WriteByte(c)
		j++
	}
	return "", false // 缺收尾引号（坏标签）
}

// gormKeyIndex gorm 键所在下标（键位形态：串首或紧跟空格，且不在引号值里
// ——gorm:docs 出现在其他键值文本里、json:"see gorm:docs" 这类引号值内部的
// 文字都不算）。
func gormKeyIndex(tag string) int {
	inQuote := false
	for i := 0; i < len(tag); i++ {
		if tag[i] == '"' && (i == 0 || tag[i-1] != '\\') {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if strings.HasPrefix(tag[i:], "gorm:") && (i == 0 || tag[i-1] == ' ') {
			return i
		}
	}
	return -1
}

// splitGormSetting 按 gorm 规则切分设置串：`;` 分隔，段尾反斜杠与下一段用
// `;` 合并（`\;` 转义不切开——gorm ParseTagSetting 同款规则）。
func splitGormSetting(str string) []string {
	names := strings.Split(str, ";")
	parsed := make([]string, 0, len(names))
	for i := 0; i < len(names); i++ {
		s := names[i]
		for strings.HasSuffix(s, "\\") && i+1 < len(names) {
			i++
			s = s[:len(s)-1] + ";" + names[i]
		}
		parsed = append(parsed, s)
	}
	return parsed
}

// mergedKeywords 两关键字集并集（升序——输出确定性）。
func mergedKeywords(a, b map[string]string) []string {
	seen := map[string]bool{}
	var keys []string
	for k := range a {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for k := range b {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// findField 按字段名查（快照保序但查名即可）。
func findField(fields []addmod.StructField, name string) (addmod.StructField, bool) {
	for _, f := range fields {
		if f.Name == name {
			return f, true
		}
	}
	return addmod.StructField{}, false
}

// sortedStructs 确定性输出序（结构体名升序）。
func sortedStructs(m addmod.ModelSnapshot) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// enumTypeKeys 枚举快照的类型键清单。
func enumTypeKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// codeNameKeys 码快照的常量名清单。
func codeNameKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// sortedStrings 升序副本（确定性输出）。
func sortedStrings(items []string) []string {
	out := append([]string{}, items...)
	sort.Strings(out)
	return out
}

// containsString 清单成员判定。
func containsString(items []string, want string) bool {
	for _, v := range items {
		if v == want {
			return true
		}
	}
	return false
}

// dedupeStrings 保序去重（同一字段的注释+默认值多次命中同一非破坏标签时合行）。
func dedupeStrings(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range items {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
