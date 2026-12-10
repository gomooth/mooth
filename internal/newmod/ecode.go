package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ecodeLineRe README 中的 ecode 号段声明行（声明形如 `ecode: 11xxx`，
// 五位制两位段 11-99；位置容错——模板仓 example 的声明在标题之后）。
// 旧制式一位段（5xxx-9xxx）与族平台段 10xxx 均不匹配——按「缺少声明」
// 报错而非静默跳过（fail loud 防漏迁：残留旧声明的仓静默跳过会把
// 占用段重新分配）。
var ecodeLineRe = regexp.MustCompile(`(?m)^\s*ecode:\s*((1[1-9]|[2-9][0-9]))xxx\s*$`)

// ecodeLooseLineRe 任意数字段的 ecode 声明行（宽松形态）——用于在严格
// 正则未命中时区分「无声明」与「声明越域」。
var ecodeLooseLineRe = regexp.MustCompile(`(?m)^\s*ecode:\s*(\d+)xxx\s*$`)

// isMarketSegment 判断宽松回查到的声明段号是否为市场模块号段：三位段号且首位
// 为 1（声明形如 `ecode: 101xxx`，码 100000-199999）。市场模块经 add-module
// 装入、号段由市场分配，不占自建号段（11-99）。
func isMarketSegment(prefix string) bool {
	return len(prefix) == 3 && prefix[0] == '1'
}

// minSegment / maxSegment 可分配模块序号范围（模块码 = 序号×1000+序号位，
// 五位 11001-99999；10 段 10000-10999 为族平台码（shared 语义码与框架
// 域码）、6 位为市场模块码保留，不参与模块分配）。
const (
	minSegment = 11
	maxSegment = 99
)

// ScanEcodeRange 扫描 modulesDir 下各模块 README 的 ecode 号段声明，返回下一空段。
// 不猜：存在无声明（缺 README，或 README 既无 11-99 段声明、也无市场模块的六位
// 号段声明）的模块目录、同段重复声明、或 11-99 段全部占用时返回 error（提示补
// README 或用 --ecode-start 显式指定）。
// modules 目录不存在视为无声明（与显式段检查语义一致）。
func ScanEcodeRange(modulesDir string) (int, error) {
	if _, err := os.Stat(modulesDir); err != nil {
		return minSegment, nil
	}
	taken, _, missing, err := declaredSegments(modulesDir)
	if err != nil {
		return 0, err
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return 0, fmt.Errorf("以下模块缺少 ecode 号段声明（README 首部 `ecode: NNxxx`（两位模块序号 11-99）），无法自动分配，请补声明或用 --ecode-start 显式指定: %s",
			strings.Join(missing, ", "))
	}
	for seg := minSegment; seg <= maxSegment; seg++ {
		if !taken[seg] {
			return seg, nil
		}
	}
	return 0, fmt.Errorf("ecode 号段 11-99 已全部占用，请检查各模块 README 声明或用 --ecode-start 显式指定")
}

// CheckEcodeSegment 校验显式指定的号段未被任何模块声明占用。
// modules 目录不存在（如渲染全新项目）视为无声明，检查通过。
// 段域校验先于占用检查——显式入口与自动扫描同一号段纪律。
// 市场模块的六位号段声明不占自建号段，不影响本检查。
func CheckEcodeSegment(modulesDir string, seg int) error {
	if seg < minSegment || seg > maxSegment {
		return fmt.Errorf("ecode 号段 %dxxx 越可分配区间（11-99；10 段属族平台码）", seg)
	}
	if _, err := os.Stat(modulesDir); err != nil {
		return nil
	}
	taken, _, _, err := declaredSegments(modulesDir)
	if err != nil {
		return err
	}
	if taken[seg] {
		return fmt.Errorf("ecode 号段 %dxxx 已被其他模块声明占用", seg)
	}
	return nil
}

// ParseEcodeSegment 从 README 源文本解析 ecode 号段声明（两位段号 11-99），
// 无声明（或旧制式一位段残留——按无声明处理）返回 false。genapi 的联动
// 连带创建共用此单一权威（声明行式样见 ecodeLineRe）。
func ParseEcodeSegment(readmeSrc string) (int, bool) {
	m := ecodeLineRe.FindStringSubmatch(readmeSrc)
	if m == nil {
		return 0, false
	}
	var seg int
	if _, err := fmt.Sscanf(m[1], "%d", &seg); err != nil {
		return 0, false
	}
	return seg, true
}

// DeclaredSegmentOwner 返回声明占用 <seg> 段的模块名（空串=无占用）。
// 同段双声明（declaredSegments 硬错误）与目录读取错误均返回 error——
// genapi 连带创建用它做跨模块段唯一性对拍：占用者是模块自身时合法
// （自声明的段对自身是分配结果），跨模块占用/双声明 fail loud。
func DeclaredSegmentOwner(modulesDir string, seg int) (string, error) {
	_, owner, _, err := declaredSegments(modulesDir)
	if err != nil {
		return "", err
	}
	return owner[seg], nil
}

// declaredSegments 收集各模块声明的号段：返回占用表、占用者表与缺少声明的
// 模块名列表。声明重复（同段两模块）视为硬错误（号段冲突）。市场模块的六位
// 号段声明不占自建号段，不进占用表与占用者表，但市场段内的同段双声明同报
// 硬错误——号段全仓唯一的纪律不因段域而异，静默放行会让撞码在运行期才暴露。
func declaredSegments(modulesDir string) (map[int]bool, map[int]string, []string, error) {
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("读取模块目录 %s 失败: %w", modulesDir, err)
	}

	taken := map[int]bool{}
	owner := map[int]string{}
	marketOwner := map[string]string{} // 市场号段声明串（如 101xxx）的占用者（同段双声明同报硬错误）
	var missing []string
	for _, e := range entries {
		if !e.IsDir() {
			continue // 非模块目录（如 modules.go 清单文件）跳过
		}
		name := e.Name()
		readme, err := os.ReadFile(filepath.Join(modulesDir, name, "README.md"))
		if err != nil {
			missing = append(missing, name)
			continue
		}
		m := ecodeLineRe.FindStringSubmatch(string(readme))
		if m == nil {
			// 宽松回查：存在 ecode 声明行但不是自建段——市场模块号段合法
			// 且不占自建段，跳过；其余（如 10xxx 族平台段、旧一位段、
			// 市场段之外的六位）报「段越域」而非「缺少声明」，避免误导
			// 用户去补一条本就存在的声明。
			if loose := ecodeLooseLineRe.FindStringSubmatch(string(readme)); loose != nil {
				if isMarketSegment(loose[1]) {
					if prev, ok := marketOwner[loose[1]]; ok {
						return nil, nil, nil, fmt.Errorf("模块 %s 与 %s 声明了同一 ecode 号段 %sxxx（号段必须全仓唯一）", prev, name, loose[1])
					}
					marketOwner[loose[1]] = name
					continue
				}
				return nil, nil, nil, fmt.Errorf("模块 %s 声明段 %sxxx 越可分配区间（11-99；10 段属族平台码），请迁移该模块号段或用 --ecode-start 显式指定", name, loose[1])
			}
			missing = append(missing, name)
			continue
		}
		var seg int
		if _, err := fmt.Sscanf(m[1], "%d", &seg); err != nil {
			return nil, nil, nil, fmt.Errorf("解析模块 %s 的号段声明失败: %w", name, err)
		}
		if prev, ok := owner[seg]; ok {
			return nil, nil, nil, fmt.Errorf("模块 %s 与 %s 声明了同一 ecode 号段 %dxxx（号段必须全仓唯一）", prev, name, seg)
		}
		owner[seg] = name
		taken[seg] = true
	}
	return taken, owner, missing, nil
}
