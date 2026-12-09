// Package upmod 市场模块升级编排：判脏（本地零网络）、破坏闸、配置段
// 捕获回放、升级执行与本地修改的三方合并。地基与安装零件复用 addmod/newmod。
package upmod

import (
	"sort"

	"github.com/gomooth/mooth/internal/addmod"
)

// DirtyReport 判脏结果（相对模块根路径，升序）。
type DirtyReport struct {
	Changed []string // 哈希不一致（内容被改）
	Extra   []string // 基线外文件（使用者新增）
	Removed []string // 基线内文件缺失（使用者删除）
}

// Clean 树是否与装时基线一致。
func (d DirtyReport) Clean() bool {
	return len(d.Changed) == 0 && len(d.Extra) == 0 && len(d.Removed) == 0
}

// CheckDirty 本地判脏（零网络）：模块树逐文件哈希 vs 装时基线清单。
// Changed=哈希不一致；Extra=基线外新增；Removed=基线内缺失——三者任一
// 非空即脏（删除与新增同样是修改）。
func CheckDirty(moduleRoot string, b *addmod.Baseline) (DirtyReport, error) {
	rep := DirtyReport{}
	hashes, err := addmod.TreeHashes(moduleRoot)
	if err != nil {
		return rep, err
	}
	for rel, hash := range hashes {
		want, ok := b.Files[rel]
		if !ok {
			rep.Extra = append(rep.Extra, rel)
			continue
		}
		if want != hash {
			rep.Changed = append(rep.Changed, rel)
		}
	}
	for rel := range b.Files {
		if _, ok := hashes[rel]; !ok {
			rep.Removed = append(rep.Removed, rel)
		}
	}
	sort.Strings(rep.Changed)
	sort.Strings(rep.Extra)
	sort.Strings(rep.Removed)
	return rep, nil
}
