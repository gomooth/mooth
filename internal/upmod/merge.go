package upmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
)

// 合并后需要人工处理的文件各自的情形（报告与报错共用）。
const (
	noteMarkers      = "冲突标记已留在文件里，解决后再提交"
	noteBinary       = "非文本文件，没有合并，本地版本保留"
	noteUpstreamGone = "新版已删除这个文件，本地版本保留"
	noteBothAdded    = "本地新增的文件，新版也有同名文件，本地版本保留，请对照新版确认"
	noteDeletedHere  = "本地删除了这个文件，新版改过它，已保留新版，确认后可手动删除"
)

// MergeOutcome 三方合并结果（路径相对模块根，升序）。
type MergeOutcome struct {
	Merged      []string // 合并干净：本地修改与新版变更都在文件里
	Conflicted  []string // 需要人工处理：文件里留着冲突标记，或没有合并、保留了本地版本
	MissingBase []string // 装时内容找不到的文件（项目的 git 历史与市场源里都没有）
}

// ErrMergeConflicts --merge 有文件没能自动合并干净：冲突标记留在文件里，或没有
// 合并而保留了某一侧的版本。模块已是新版、基线已推进，人工处理后再提交。命令层
// 据此以非零退出码结束并打印文件清单。
var ErrMergeConflicts = errors.New("合并存在冲突")

// MergeDirtyFiles 对 dirty 里的已改文件做三方合并：base 为装时内容（见
// installContents），ours 为工作区里的本地文件，theirs 为 newRoot 下的新版文件；
// 合并结果写回工作区，冲突留标记。读的是工作区文件，已提交与未提交的本地修改
// 同一口径。装时内容先找齐，缺任何一个都不写任何文件，返回错误并列出这些文件
// 与出路。做不了三方合并的文件（非文本、新版已删除）保留本地版本并列入
// Conflicted，不算失败。
func MergeDirtyFiles(repoRoot, modulePath string, dirty DirtyReport, b *addmod.Baseline, newRoot string) (MergeOutcome, error) {
	oc := MergeOutcome{}
	oursRoot := filepath.Join(repoRoot, filepath.FromSlash(modulePath))
	plan := splitMergeable(dirty, oursRoot, newRoot)
	var missing []string
	var fetchFail string
	plan.bases, missing, fetchFail = installContents(repoRoot, modulePath, plan.mergeable, b, "")
	oc.MissingBase = missing
	if len(missing) > 0 {
		return oc, errMissingBase(missing, b, fetchFail)
	}
	for rel := range plan.blocked {
		oc.Conflicted = append(oc.Conflicted, rel)
	}
	merged, conflicted, err := mergeBases(oursRoot, newRoot, plan.mergeable, plan.bases)
	if err != nil {
		return oc, err
	}
	oc.Merged = merged
	oc.Conflicted = append(oc.Conflicted, conflicted...)
	sort.Strings(oc.Conflicted)
	return oc, nil
}

// installContents 取已改文件的装时内容（文件 → 内容），两个来源依次取：项目 git
// 历史里与安装基线哈希相同的版本；取不到时市场源里已装版本的同名文件（见
// fillFromMarket）。两个来源都取不到的文件列入 missing；向市场源补取已装版本失败时
// fetchFail 是 git 报告的原因。cacheDir 是远端市场源的克隆缓存目录（空=缺省位置）。
func installContents(repoRoot, modulePath string, changed []string, b *addmod.Baseline, cacheDir string) (contents map[string][]byte, missing []string, fetchFail string) {
	contents = make(map[string][]byte, len(changed))
	for _, rel := range changed {
		base, ok := baselineContent(repoRoot, filepath.ToSlash(filepath.Join(modulePath, rel)), b.Files[rel])
		if !ok {
			missing = append(missing, rel)
			continue
		}
		contents[rel] = base
	}
	missing, fetchFail = fillFromMarket(contents, missing, b, path.Base(modulePath), cacheDir)
	return contents, missing, fetchFail
}

// fillFromMarket 从市场源里已装版本补齐装时内容：取到的写进 contents，返回仍然取
// 不到的文件，以及补取失败时 git 报告的原因（没有补取或补取成功时为空串）。市场源
// 指安装基线记录的市场源与已装版本，依次找——
//   - 市场源是本地 git 仓：按已装版本取该文件；
//   - 远端形态而该版本的克隆还在缓存里：读缓存里的文件；
//   - 都没有：在临时目录里按已装版本浅取一次市场源再取文件（联网）。
//
// 每一处取回的内容都要与安装基线记录的哈希相符才采用。安装基线没有记录市场源
// 时无从取起。
func fillFromMarket(contents map[string][]byte, files []string, b *addmod.Baseline, name, cacheDir string) ([]string, string) {
	if len(files) == 0 || b.Source == "" || strings.HasPrefix(b.Version, "-") {
		return files, ""
	}
	// git 取版基准：装时 ref（模块 tag / commit sha），旧格式基线无 ref 回退
	// version——版本串不再是 git 引用（模块版本是模块自己的 tag）
	spec := b.RefOrVersion()
	prefix := "modules/" + name + "/"
	take := func(rel string, data []byte, err error) {
		if err == nil && bytesSha(data) == b.Files[rel] {
			contents[rel] = data
		}
	}
	pending := func() (rest []string) {
		for _, rel := range files {
			if _, ok := contents[rel]; !ok {
				rest = append(rest, rel)
			}
		}
		return rest
	}

	if info, err := os.Stat(b.Source); err == nil && info.IsDir() {
		for _, rel := range files {
			data, err := gitShow(b.Source, spec+":"+prefix+rel)
			take(rel, data, err)
		}
	}
	rest := pending()
	if len(rest) == 0 {
		return nil, ""
	}
	if dir := addmod.CachedSource(name, b.Source, cacheLookupVersion(b), cacheDir); dir != "" {
		for _, rel := range rest {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(prefix+rel)))
			take(rel, data, err)
		}
	}
	rest = pending()
	if len(rest) == 0 {
		return nil, ""
	}
	dir, failReason := fetchVersion(b.Source, spec)
	if dir == "" {
		return pending(), failReason
	}
	defer os.RemoveAll(dir)
	for _, rel := range rest {
		data, err := gitShow(dir, "FETCH_HEAD:"+prefix+rel)
		take(rel, data, err)
	}
	return pending(), ""
}

// cacheLookupVersion 缓存键版本：仅装时取版是模块 tag（或旧格式基线无 ref、
// 版本即取版处）时缓存里才有对应条目；ref 是 commit sha / HEAD 形态没有
// 可复用条目，返回空串（走补取分支）。
func cacheLookupVersion(b *addmod.Baseline) string {
	if b.Version == "" {
		return ""
	}
	if b.Ref == "" || strings.HasSuffix(b.Ref, "/v"+b.Version) {
		return b.Version
	}
	return ""
}

// gitShow 仓 dir 里 <版本>:<路径> 指向的文件内容。
func gitShow(dir, spec string) ([]byte, error) {
	return exec.Command("git", "-C", dir, "show", spec).Output()
}

// fetchVersion 按版本把市场源浅取到一个临时目录（只取对象，不检出），返回该目录
// ——其中的 FETCH_HEAD 即已装版本。取不到时目录为空串，failReason 是 git 写进标准
// 错误的首行（没有输出时是运行错误本身）。
func fetchVersion(source, version string) (dir, failReason string) {
	dir, err := os.MkdirTemp("", "mooth-market-")
	if err != nil {
		return "", ""
	}
	if failReason = gitFailReason(exec.Command("git", "-C", dir, "init", "-q")); failReason != "" {
		_ = os.RemoveAll(dir)
		return "", failReason
	}
	if failReason = gitFailReason(marketFetchCmd(dir, source, version)); failReason != "" {
		_ = os.RemoveAll(dir)
		return "", failReason
	}
	return dir, ""
}

// marketFetchCmd 向市场源补取已装版本的命令（只取对象，不检出）。这条命令禁用 git
// 的终端提示：远端需要鉴权而本机没有凭据时，git 会停下来等人输入，命令就此挂住；
// 禁用后取不到凭据直接失败。
func marketFetchCmd(dir, source, version string) *exec.Cmd {
	cmd := exec.Command("git", "-C", dir, "fetch", "--quiet", "--depth", "1", "--", source, version)
	// 环境变量同名时以最后一个为准：使用者环境里设了别的值，这条命令也不提示
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// gitFailReason 运行 git 命令：成功返回空串；失败时返回它写进标准错误的首行（没有
// 输出时返回运行错误本身）。标准输出不接到本进程。
func gitFailReason(cmd *exec.Cmd) string {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return ""
	}
	line, _, _ := strings.Cut(stderr.String(), "\n")
	if line = strings.TrimSpace(line); line != "" {
		return line
	}
	return err.Error()
}

// baselineContent 在 git 历史里找装时内容：relPath 是仓库根下的路径，逐个取该路径
// 的历史版本（git log --format=%H -- <path>），sha256 与安装基线记录的 wantSha
// 相等的那个版本就是装时内容。找不到返回 false——装后从未提交过原貌就被改掉、
// 仓还没有任何提交、不是 git 仓都是这种情形。
func baselineContent(repoRoot, relPath, wantSha string) ([]byte, bool) {
	out, err := exec.Command("git", "-C", repoRoot, "log", "--format=%H", "--", relPath).Output()
	if err != nil {
		return nil, false
	}
	for _, commit := range strings.Fields(string(out)) {
		// <提交>:./<路径> 的路径相对 git 的启动目录（-C 指定的仓库根），项目在
		// 仓库的子目录下时同样成立
		blob, err := exec.Command("git", "-C", repoRoot, "show", commit+":./"+relPath).Output()
		if err != nil {
			continue
		}
		sum := sha256.Sum256(blob)
		if hex.EncodeToString(sum[:]) == wantSha {
			return blob, true
		}
	}
	return nil, false
}

// mergePlan 写盘之前定下的合并安排：哪些已改文件走三方合并，哪些保留本地版本。
// 走三方合并的文件的装时内容也在这里取齐——合并发生在新版装好之后，那时再取不到
// 就得回滚整个升级，所以写盘之前取好，合并时沿用。
type mergePlan struct {
	mergeable []string          // 走三方合并的已改文件
	bases     map[string][]byte // 走三方合并的文件的装时内容（模块内相对路径 → 内容）
	blocked   map[string]string // 不合并、保留本地版本的已改文件 → 情形
}

// splitMergeable 把已改文件分成能三方合并的与做不了三方合并的两类（后者带各自的
// 情形）。oursRoot 下是本地文件，newRoot 下是新版文件。
func splitMergeable(dirty DirtyReport, oursRoot, newRoot string) mergePlan {
	var plan mergePlan
	for _, rel := range dirty.Changed {
		ours := filepath.Join(oursRoot, filepath.FromSlash(rel))
		theirs := filepath.Join(newRoot, filepath.FromSlash(rel))
		if note := mergeBlocker(ours, theirs); note != "" {
			if plan.blocked == nil {
				plan.blocked = map[string]string{}
			}
			plan.blocked[rel] = note
			continue
		}
		plan.mergeable = append(plan.mergeable, rel)
	}
	return plan
}

// mergeBlocker 文件做不了三方合并的原因（空串=可以合并）：任一侧是非文本文件，或
// 新版没有这个文件。这两种情形下本地版本原样保留。
func mergeBlocker(oursPath, theirsPath string) string {
	if _, err := os.Stat(theirsPath); errors.Is(err, os.ErrNotExist) {
		return noteUpstreamGone
	}
	for _, p := range []string{oursPath, theirsPath} {
		text, err := isTextFile(p)
		if err != nil {
			return "" // 读不了的文件交给合并步骤报出实际的错误
		}
		if !text {
			return noteBinary
		}
	}
	return ""
}

// localMerge 升级前的本地修改合回新版的结果（报告与退出码的依据）。
type localMerge struct {
	merged     []string          // 三方合并干净的已改文件
	conflicted []string          // 需要人工处理的文件
	extras     []string          // 本地新增、已在新版里的文件
	removed    []string          // 本地删除、已在新版里重新删除的文件
	notes      map[string]string // 需要人工处理的文件各自的情形
}

// markerCount 留着冲突标记的文件数。
func (m localMerge) markerCount() int {
	n := 0
	for _, rel := range m.conflicted {
		if m.notes[rel] == noteMarkers {
			n++
		}
	}
	return n
}

// hasConflictMarkers 是否有文件留着冲突标记（这样的树编译必败）。
func (m localMerge) hasConflictMarkers() bool {
	return m.markerCount() > 0
}

// mergeBackLocal 新版装好之后，把升级前的本地修改合回工作区：升级前的工作区原样
// 在 backupDir 里，新版在 moduleRoot 里。本地新增的文件放回，已改文件放回本地
// 版本后三方合并，本地删除重新应用；合不拢的列为需要人工处理。
func mergeBackLocal(moduleRoot, backupDir string, dirty DirtyReport, plan mergePlan, b *addmod.Baseline, newRoot string) (localMerge, error) {
	lm := localMerge{notes: map[string]string{}}
	at := func(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }

	// 本地新增的文件放回；新版也有同名文件而内容不同时保留本地版本
	for _, rel := range dirty.Extra {
		lm.extras = append(lm.extras, rel)
		if sameFile(at(backupDir, rel), at(newRoot, rel)) {
			continue // 新版带来了内容相同的文件，工作区里已是这份内容
		}
		if err := copyLocalFile(at(backupDir, rel), at(moduleRoot, rel)); err != nil {
			return lm, err
		}
		if fileExists(at(newRoot, rel)) {
			lm.conflicted = append(lm.conflicted, rel)
			lm.notes[rel] = noteBothAdded
		}
	}

	// 已改文件放回本地版本：走三方合并的以此为合并的本地一侧，不合并的就此保留
	blocked := make([]string, 0, len(plan.blocked))
	for rel, note := range plan.blocked {
		blocked = append(blocked, rel)
		lm.notes[rel] = note
	}
	sort.Strings(blocked)
	for _, rel := range append(append([]string{}, plan.mergeable...), blocked...) {
		if err := copyLocalFile(at(backupDir, rel), at(moduleRoot, rel)); err != nil {
			return lm, err
		}
	}
	lm.conflicted = append(lm.conflicted, blocked...)

	// 本地删除重新应用：新版没改这个文件就再删一次，改过则保留新版
	for _, rel := range dirty.Removed {
		if !fileExists(at(newRoot, rel)) {
			continue // 新版也删除了这个文件
		}
		if fileSha(at(newRoot, rel)) != b.Files[rel] {
			lm.conflicted = append(lm.conflicted, rel)
			lm.notes[rel] = noteDeletedHere
			continue
		}
		if err := os.Remove(at(moduleRoot, rel)); err != nil {
			return lm, fmt.Errorf("重新删除 %s 失败: %w", rel, err)
		}
		lm.removed = append(lm.removed, rel)
	}

	merged, conflicted, err := mergeBases(moduleRoot, newRoot, plan.mergeable, plan.bases)
	if err != nil {
		return lm, err
	}
	lm.merged = merged
	for _, rel := range conflicted {
		lm.conflicted = append(lm.conflicted, rel)
		lm.notes[rel] = noteMarkers
	}
	sort.Strings(lm.conflicted)
	return lm, nil
}

// mergeBases 逐个文件三方合并：ours 是 oursRoot 下的本地文件，base 是 bases 里的
// 装时内容，theirs 是 newRoot 下的新版文件，结果写回本地文件。返回合并干净的文件
// 与留着冲突标记的文件。
func mergeBases(oursRoot, newRoot string, files []string, bases map[string][]byte) (merged, conflicted []string, err error) {
	tmp, err := os.MkdirTemp("", "mooth-merge-")
	if err != nil {
		return nil, nil, fmt.Errorf("建合并用的临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmp)
	for i, rel := range files {
		ours := filepath.Join(oursRoot, filepath.FromSlash(rel))
		theirs := filepath.Join(newRoot, filepath.FromSlash(rel))
		basePath := filepath.Join(tmp, fmt.Sprintf("base-%d", i))
		if err := os.WriteFile(basePath, bases[rel], 0o600); err != nil {
			return nil, nil, fmt.Errorf("写装时内容的临时文件失败: %w", err)
		}
		conflicts, err := mergeFile(ours, basePath, theirs)
		if err != nil {
			return nil, nil, fmt.Errorf("合并 %s 失败: %w", rel, err)
		}
		if conflicts > 0 {
			conflicted = append(conflicted, rel)
		} else {
			merged = append(merged, rel)
		}
	}
	return merged, conflicted, nil
}

// writeMergeReport 合并结果报告。
func writeMergeReport(out io.Writer, lm localMerge) {
	if len(lm.merged) > 0 {
		if len(lm.conflicted) == 0 {
			fmt.Fprintf(out, "✅ 本地修改已合并回新版本（合并 %d 个文件，无冲突）\n", len(lm.merged))
		} else {
			fmt.Fprintf(out, "ℹ️  本地修改已合并回新版本（合并 %d 个文件）\n", len(lm.merged))
		}
	}
	if len(lm.conflicted) > 0 {
		fmt.Fprintf(out, "⚠️  %d 个文件需要人工处理:\n", len(lm.conflicted))
		for _, rel := range lm.conflicted {
			fmt.Fprintf(out, "  - %s：%s\n", rel, lm.notes[rel])
		}
	}
	if len(lm.extras) > 0 {
		fmt.Fprintf(out, "ℹ️  本地新增的文件已放回: %s\n", strings.Join(lm.extras, "、"))
	}
	if len(lm.removed) > 0 {
		fmt.Fprintf(out, "ℹ️  本地删除已重新应用: %s\n", strings.Join(lm.removed, "、"))
	}
}

// errMergeConflicts 需要人工处理的文件清单随错误返回（命令层打印后以非零退出码
// 结束）。
func errMergeConflicts(lm localMerge, version string) error {
	lines := make([]string, 0, len(lm.conflicted))
	for _, rel := range lm.conflicted {
		lines = append(lines, rel+"（"+lm.notes[rel]+"）")
	}
	return fmt.Errorf("%w：%d 个文件需要人工处理（模块已是 %s，处理后再提交）\n  %s",
		ErrMergeConflicts, len(lm.conflicted), version, strings.Join(lines, "\n  "))
}

// errMissingBase 装时内容找不到的报错：列出文件与出路；向市场源补取已装版本失败时
// （fetchFail 非空）带上 git 报告的原因。整体仍是找不到装时内容的拒绝。
func errMissingBase(missing []string, b *addmod.Baseline, fetchFail string) error {
	var msg strings.Builder
	fmt.Fprintf(&msg, "找不到 %d 个文件的装时内容，没有合并任何文件（装时内容先取项目 git 历史里与安装基线哈希相同的版本，取不到时取安装基线记录的市场源里已装版本 %s 的同名文件；两处都取不到、或取回的内容与安装基线哈希不符的文件找不到）:\n  %s",
		len(missing), b.Version, strings.Join(missing, "\n  "))
	if fetchFail != "" {
		fmt.Fprintf(&msg, "\n向市场源 %s 补取已装版本 %s 失败: %s", b.Source, b.Version, fetchFail)
	}
	fmt.Fprintf(&msg, "\n出路: 设法取得这些文件在已装版本 %s 的原貌（例如另一份市场源克隆），恢复进工作区并提交一次，再还原你的修改后重试 --merge；或改用 --force，升级后手工重放你的修改", b.Version)
	return errors.New(msg.String())
}

// mergeFile 单文件三方合并（git merge-file ours base theirs），结果就地写回 ours。
// 返回值是冲突块数（大于 0 时冲突标记留在文件里，不算失败）。
func mergeFile(oursPath, basePath, theirsPath string) (int, error) {
	cmd := exec.Command("git", "merge-file",
		"-L", "本地修改", "-L", "装时内容", "-L", "上游新版",
		oursPath, basePath, theirsPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return 0, fmt.Errorf("git merge-file 失败: %v\n%s", err, out)
		}
		// 退出码是冲突块数（上限 127）；出错时是 255
		if code := ee.ExitCode(); code < 0 || code > 127 {
			return 0, fmt.Errorf("git merge-file 失败（退出码 %d）: %v\n%s", code, err, out)
		}
		return ee.ExitCode(), nil
	}
	return 0, nil
}

// textSniffLen 判定文本文件时检查的开头字节数（与 git 的二进制判定同口径）。
const textSniffLen = 8000

// isTextFile 文件开头不含 NUL 字节即视为文本（git 的二进制判定口径）。
func isTextFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, textSniffLen)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	return bytes.IndexByte(buf[:n], 0) < 0, nil
}

// copyLocalFile 把升级前工作区里的一个文件放回新版（保留权限位）。
func copyLocalFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("读升级前的文件失败: %w", err)
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(src); err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("建目录失败: %w", err)
	}
	if err := os.WriteFile(dst, data, perm); err != nil {
		return fmt.Errorf("放回本地文件失败: %w", err)
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// sameFile 两个文件内容相同（任一个不存在即不同）。
func sameFile(a, b string) bool {
	return fileExists(a) && fileExists(b) && fileSha(a) == fileSha(b)
}

// fileSha 文件内容的 sha256（读不了返回空串）。
func fileSha(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return bytesSha(data)
}

// bytesSha 内容的 sha256（十六进制）。
func bytesSha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
