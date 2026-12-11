package modver

import (
	"fmt"
	"strings"
)

// State 已装模块相对市场源的状态。
type State string

// 已装状态五枚举。
const (
	StateLatest     State = "latest"     // 已是最新发布版
	StateBehind     State = "behind"     // 落后市场源若干个正式版
	StateUnreleased State = "unreleased" // 装的是未发布内容（ref 非 tag，无法按版本比对）
	StateLegacy     State = "legacy"     // 旧格式基线，记录形态无法比对版本
	StateUnknown    State = "unknown"    // 无法判定（版本发现失败 / 本地形态 / 市场源无版本）
)

// 旧格式基线的安装记录格式编号（格式化安装记录时代，只记版本串不记 tag ref）。
const legacyFormat = 2

// Installed 一条已装模块记录的版本侧信息。
type Installed struct {
	Name    string // 模块名
	Version string // 已装版本串（不带 v；local: 形态与旧格式记录原样保存）
	Ref     string // 安装时的 git 引用（模块版本 tag 名或提交 sha）
	Format  int    // 安装记录格式编号
}

// Status 已装模块相对市场源的判定结果。
type Status struct {
	Module  string // 模块名
	Version string // 已装版本串
	Latest  string // 市场源最新正式版
	State   State  // 状态
	Behind  int    // 落后的正式版数（不计时为 -1）
	Head    bool   // 装的是否为非 tag 引用（head/提交形态）
}

// IsHead 判断已装记录是否为非版本 tag 引用：Ref 非空且不等于该版本的模块 tag 名。
func IsHead(inst Installed) bool {
	return inst.Ref != "" && inst.Ref != Tag(inst.Name, inst.Version)
}

// isLocal 判断版本串是否为本地市场源形态（local: 前缀，无法与市场源比对）。
func isLocal(version string) bool {
	return strings.HasPrefix(version, "local:")
}

// Evaluate 依据市场源版本列表判定已装模块的状态。tagsErr 非空、本地形态、市场源
// 无可用版本时均为 unknown；旧格式基线（Format==legacyFormat）在市场源有版本时判
// legacy；Ref 为非 tag 引用时判 unreleased（Latest 仍取市场源最新正式版）；其余按
// 版本序比对，落后的正式版数记入 Behind。
func Evaluate(inst Installed, tags []string, tagsErr error) Status {
	st := Status{Module: inst.Name, Version: inst.Version, Behind: -1}
	if tagsErr != nil {
		st.State = StateUnknown
		return st
	}
	if isLocal(inst.Version) {
		st.State = StateUnknown
		return st
	}
	latest := Latest(tags)
	if len(tags) == 0 || latest == "" {
		st.State = StateUnknown
		return st
	}
	st.Latest = latest
	if inst.Format == legacyFormat {
		st.State = StateLegacy
		return st
	}
	if IsHead(inst) {
		st.State = StateUnreleased
		st.Head = true
		return st
	}
	behind := Since(tags, inst.Version)
	if len(behind) > 0 {
		st.State = StateBehind
		st.Behind = len(behind)
		return st
	}
	st.State = StateLatest
	st.Behind = 0
	return st
}

// Display 已装版本的人读展示：普通记录展示版本串（head 形态追加 +head 后缀）；
// local: 形态与旧格式记录原样返回。
func Display(inst Installed) string {
	if isLocal(inst.Version) || inst.Format == legacyFormat {
		return inst.Version
	}
	if IsHead(inst) {
		return inst.Version + "+head"
	}
	return inst.Version
}

// Describe 状态的人读文案。
func Describe(st Status) string {
	switch st.State {
	case StateLatest:
		// 已装版本高于市场最新发布（两个版本照实写明——规格 §9.1）；Latest
		// 为空串（源无 tag）时不加括注
		if st.Latest != "" && st.Version != "" && Compare(st.Version, st.Latest) > 0 {
			return fmt.Sprintf("已最新（已装 %s 高于市场最新发布 %s）", st.Version, st.Latest)
		}
		return "已最新"
	case StateBehind:
		return fmt.Sprintf("可升级（落后 %d 版）", st.Behind)
	case StateUnreleased:
		if st.Latest == st.Version {
			return fmt.Sprintf("已装为未发布内容（基于 %s，即当前最新发布版）", st.Version)
		}
		return fmt.Sprintf("可升级（已装为未发布内容，基于 %s；最新发布 %s）", st.Version, st.Latest)
	case StateLegacy:
		return "可升级（已装为旧格式基线，无法比对版本；建议升级）"
	default:
		return "无法确定最新版"
	}
}
