package tmplup

import (
	"sort"
	"strings"
)

// Ownership 文件所有权归属：升级动作与使用者现状冲突时谁说了算。
type Ownership int

const (
	OwnPlatform Ownership = iota // 平台权威：以模板为准（缺省）
	OwnProject                   // 项目权威：以使用者现状为准，升级永不覆盖、不复活
	OwnAppend                    // 追加友好：本地保留，上游增量另行合并
)

func (o Ownership) String() string {
	switch o {
	case OwnPlatform:
		return "平台权威"
	case OwnProject:
		return "项目权威"
	case OwnAppend:
		return "追加友好"
	}
	return "未知"
}

// projectOwnedFiles 项目权威精确集合（数据表形态，为将来模板声明清单留口）。
var projectOwnedFiles = map[string]struct{}{
	"CHANGELOG.md": {},
	"CLAUDE.md":    {},
	"README.md":    {},
	"LICENSE.md":   {},
}

// projectOwnedPrefixes 项目权威前缀集合（目录级整树归使用者）。
var projectOwnedPrefixes = []string{
	".claude/rules/project/",
}

// appendFriendlyFiles 追加友好精确集合：本地保留，上游增量另行合并。
var appendFriendlyFiles = map[string]struct{}{
	".gitignore": {},
}

// OwnershipOf 判定路径的所有权归属：项目权威精确集合与前缀
// `.claude/rules/project/` 优先，其次追加友好，其余平台权威。
func OwnershipOf(p string) Ownership {
	if _, ok := projectOwnedFiles[p]; ok {
		return OwnProject
	}
	if _, ok := appendFriendlyFiles[p]; ok {
		return OwnAppend
	}
	for _, prefix := range projectOwnedPrefixes {
		if strings.HasPrefix(p, prefix) {
			return OwnProject
		}
	}
	return OwnPlatform
}

// applyOwnership 按所有权改写八象限决策（项目权威路径只认使用者现状）：
// ours 有 → 一律保留本地并记入 ProjectOwned；上游本版也改过（target 与
// base、ours 皆不同）且非 CHANGELOG.md 时再记 ProjectOwnedStale 提醒对账；
// ours 无而 target 有 → 跳过不复活；两者皆无 → 决策维持原判。base 为空
// 即首跑对拍：没有「上游本版改过」可比，不产 stale 记录。项目权威的保留
// 从 KeptLocal 移除——那是所有权裁决，不是「上游未改的本地改动」。追加
// 友好与平台权威路径不在此改写。
func applyOwnership(cls *Classification, base, ours, target map[string]string) {
	bootstrap := len(base) == 0
	for i := range cls.Decisions {
		d := &cls.Decisions[i]
		if OwnershipOf(d.Path) != OwnProject {
			continue
		}
		o, inOurs := ours[d.Path]
		_, inTarget := target[d.Path]
		switch {
		case inOurs:
			d.Action = ActKeep
			cls.ProjectOwned = appendIfAbsent(cls.ProjectOwned, d.Path)
			if !bootstrap && target[d.Path] != base[d.Path] && target[d.Path] != o && d.Path != "CHANGELOG.md" {
				cls.ProjectOwnedStale = appendIfAbsent(cls.ProjectOwnedStale, d.Path)
			}
		case inTarget:
			d.Action = ActSkip
		}
	}
	cls.ProjectOwned = sortedUnique(cls.ProjectOwned)
	cls.ProjectOwnedStale = sortedUnique(cls.ProjectOwnedStale)
	cls.KeptLocal = dropOwned(cls.KeptLocal)
}

// autoMergeAppendFriendly 追加友好文件（.gitignore）的自动三方合并，执行
// 形态排在备份之后、--merge 的判脏合并之前——备份留的是合并前的本地内容。
// 逐个处理所有权为追加友好的争议决策：
//   - ActDirty（双边都改过）：无 base 可比 → 保留本地并记 noBase（上游有
//     变化但没有基线，合并不了）；有 base → mergeFile 三方合并，合净翻
//     ActMerged 记 merged，冲突或失败保持 ActDirty 记 conflicted（交判脏
//     出路处理）。
//   - 自举（!hasBase）的 ActReceive（Q6 差异接收）：本地已有的追加友好
//     文件不得被上游版整文件覆盖 → ActKeep 并记 noBase。
//
// dryRun 为真用 git merge-file -p 试算、零写盘。决策按路径有序，返回的
// 三个清单亦有序，供报告段使用。
func autoMergeAppendFriendly(repoRoot, baseDir, targetDir string, cls *Classification, dryRun bool, hasBase bool) (merged, conflicted, noBase []string) {
	for i := range cls.Decisions {
		d := &cls.Decisions[i]
		if OwnershipOf(d.Path) != OwnAppend {
			continue
		}
		switch {
		case d.Action == ActDirty:
			if !hasBase {
				d.Action = ActKeep
				noBase = append(noBase, d.Path)
				continue
			}
			if c, err := mergeFile(repoRoot, baseDir, targetDir, d.Path, dryRun); err != nil || c > 0 {
				conflicted = append(conflicted, d.Path) // 保持 ActDirty，交判脏出路
				continue
			}
			d.Action = ActMerged
			merged = append(merged, d.Path)
		case !hasBase && d.Action == ActReceive && d.Q == Q6:
			d.Action = ActKeep
			noBase = append(noBase, d.Path)
		}
	}
	return merged, conflicted, noBase
}

// dropAppendResolved 自动合并后修正判脏清单：合净（ActMerged）与无基线保留
// 本地（ActKeep·noBase）的不再是判脏；冲突未合净的留在其中（判脏数与出路
// 同其它判脏文件）。
func dropAppendResolved(dirty, merged, noBase []string) []string {
	resolved := map[string]bool{}
	for _, p := range merged {
		resolved[p] = true
	}
	for _, p := range noBase {
		resolved[p] = true
	}
	out := make([]string, 0, len(dirty))
	for _, f := range dirty {
		if !resolved[f] {
			out = append(out, f)
		}
	}
	return out
}

// appendIfAbsent 追加缺失项（去重）。
func appendIfAbsent(list []string, p string) []string {
	for _, v := range list {
		if v == p {
			return list
		}
	}
	return append(list, p)
}

// sortedUnique 排序并去重（报告确定性）。
func sortedUnique(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	sort.Strings(list)
	out := list[:0]
	for i, v := range list {
		if i == 0 || v != list[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// dropOwned 从清单中剔除项目权威路径。
func dropOwned(list []string) []string {
	out := list[:0]
	for _, p := range list {
		if OwnershipOf(p) != OwnProject {
			out = append(out, p)
		}
	}
	return out
}
