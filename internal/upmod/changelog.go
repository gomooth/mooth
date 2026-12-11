package upmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/modver"
)

// maxChangelogReleases 预演变更记录最多列出的发布版数：途经版超过这个数时
// 只取最近的一批（目标版排在最后，必在列）。
const maxChangelogReleases = 10

// changelogSource 途经各版变更记录的读取源：本地 git 源填 localDir（按模块
// tag 直接 git show）；远端填 remote（逐版浅取市场源后 git show——每版一次
// 取，属允许的联网行为，取的对象只进临时目录）。
type changelogSource struct {
	localDir string
	remote   string
}

// releases 依次读 via（升序、含目标版）各版的模块变更记录，解析出该版的发布
// 节。目标版直接读 targetRoot 下的 CHANGELOG.md（目标版已检出，零取）；其余
// 版本本地 git 源按模块 tag 直接读，远端逐版浅取。读不到或解析不了的版本不
// 入列（容忍个别历史版本缺记录），返回值永不为 nil。
func (cs changelogSource) releases(name string, via []string, targetVersion, targetRoot string) []modver.Release {
	if len(via) > maxChangelogReleases {
		via = via[len(via)-maxChangelogReleases:]
	}
	rs := []modver.Release{}
	for _, v := range via {
		var data []byte
		switch {
		case v == targetVersion:
			data, _ = os.ReadFile(filepath.Join(targetRoot, modver.ChangelogFile))
		case cs.localDir != "":
			data, _ = gitShow(cs.localDir, modver.Tag(name, v)+":modules/"+name+"/"+modver.ChangelogFile)
		case cs.remote != "":
			dir, _ := fetchVersion(cs.remote, modver.Tag(name, v))
			if dir == "" {
				continue
			}
			data, _ = gitShow(dir, "FETCH_HEAD:modules/"+name+"/"+modver.ChangelogFile)
			_ = os.RemoveAll(dir)
		}
		parsed, err := modver.ParseChangelog(data)
		if err != nil {
			continue
		}
		for _, r := range parsed {
			if r.Version == v {
				rs = append(rs, r)
				break
			}
		}
	}
	return rs
}

// reportHeader 预演报告的标题行素材：模块名、已装版本展示、目标版本，以及
// 途经的正式版（升序、含目标版；空=无法确定，如 HEAD 形态或旧格式基线）。
type reportHeader struct {
	Name string
	From string
	To   string
	Via  []string
	Head bool // 目标为主干当前内容（HEAD 形态——via 恒空，文案改说「无途经版本」）
}

// line 标题行：能确定途经版时附括注（途经 …），否则不带。
func (h reportHeader) line() string {
	if len(h.Via) == 0 {
		return fmt.Sprintf("🔍 预演: 模块 %s %s → %s", h.Name, h.From, h.To)
	}
	return fmt.Sprintf("🔍 预演: 模块 %s %s → %s（途经 %s）", h.Name, h.From, h.To, strings.Join(h.Via, "、"))
}
