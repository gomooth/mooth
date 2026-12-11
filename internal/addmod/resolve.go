package addmod

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gomooth/mooth/internal/modver"
)

// Resolved 取版结果：Install 与升级链共用的源事实。
type Resolved struct {
	Dir     string // 源目录（含 modules/<name>；Temp 时为临时目录）
	Ref     string // 取版 ref（模块 tag 或 commit sha；非 git 本地源为空）
	Version string // 取版处的模块声明版本
	Source  string // 写入基线的源地址（远端地址或本地源路径）
	Local   bool   // 本地源形态（Source 为本地路径）
	Temp    bool   // Dir 是否临时（调用方用完删除）
}

// isHeadInput 版本输入是「当前主干」语义（不分大小写识别）。
func isHeadInput(version string) bool {
	return strings.EqualFold(strings.TrimSpace(version), modver.Head)
}

// Resolve 解析安装/升级的取版源：
//   - 已解析结果直通（升级链传入 Resolved——零网络）；
//   - 本地源：非 git 目录只认当前内容（按版本取版报错）；git 仓缺省取
//     工作区当前内容（Ref=HEAD sha，声明版本的 tag 恰指 HEAD 时记 tag），
//     按模块版本取版经 ExportSubtree 导出子树（不在源仓留任何痕迹）；
//   - 远端：出厂模块不适用版本（随模板演进）；成品模块缺省取最新发布版
//     （模块 tag，缓存复用零克隆），HEAD 取默认分支（每次重拉），显式
//     版本不在发布列表即报错（整仓 tag 已退役）。
func Resolve(opts Options) (Resolved, error) {
	if opts.Resolved != nil {
		return *opts.Resolved, nil
	}
	if opts.Source != "" {
		return resolveLocal(opts)
	}
	return resolveRemote(opts)
}

// resolveLocal 本地源形态取版。
func resolveLocal(opts Options) (Resolved, error) {
	res := Resolved{Source: opts.Source, Local: true}
	sha := gitHeadSha(opts.Source)
	if opts.Version != "" && !isHeadInput(opts.Version) {
		if sha == "" {
			return res, fmt.Errorf("本地源 %s 不是 git 仓，无法按 --version %s 取版（取当前内容请去掉 --version）", opts.Source, opts.Version)
		}
		ref, version, _, err := modver.Normalize(opts.Name, opts.Version)
		if err != nil {
			return res, err
		}
		tags := localModuleTags(opts.Source, opts.Name)
		if !containsString(tags, version) {
			return res, fmt.Errorf("市场源 %s 没有模块 %s 的版本 %s（可用版本: %s）",
				opts.Source, opts.Name, version, joinVersions(tags))
		}
		tmp, err := os.MkdirTemp("", "mooth-module-")
		if err != nil {
			return res, err
		}
		if err := ExportSubtree(opts.Source, ref, "modules/"+opts.Name, tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return res, err
		}
		res.Dir, res.Ref, res.Version, res.Temp = tmp, ref, version, true
		return res, nil
	}

	// 当前工作区内容
	res.Dir = opts.Source
	declVersion, err := declaredVersion(opts.Source, opts.Name)
	if err != nil {
		return res, err
	}
	res.Version = declVersion
	if sha != "" {
		res.Ref = sha
		// 声明版本的 tag 恰指 HEAD 且子树无未提交改动：记 tag 名（稳定 ref）。
		// 脏树记 sha（head 形态）——tag 名会让后续升级把未提交改动当干净树覆盖。
		if res.Version != "" && opts.Name != "" && !localSubtreeDirty(opts.Source, opts.Name) {
			tag := modver.Tag(opts.Name, res.Version)
			if commit, err := revParseCommit(opts.Source, tag); err == nil && commit == sha {
				res.Ref = tag
			}
		}
	}
	return res, nil
}

// localSubtreeDirty 本地源仓 modules/<name> 子树是否有未提交改动
// （git status --porcelain 只看该子树；非 git 仓或 git 失败视为不脏——
// 非 git 源本就无 tag 可记，走无 ref 形态）。
func localSubtreeDirty(repoDir, name string) bool {
	out, err := exec.Command("git", "-C", repoDir, "status", "--porcelain", "--",
		"modules/"+name).CombinedOutput()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// resolveRemote 远端形态取版。
func resolveRemote(opts Options) (Resolved, error) {
	remote := opts.Remote
	if remote == "" {
		remote = DefaultRemote
	}
	res := Resolved{Source: remote}
	name := opts.Name

	// 出厂模块随模板演进，版本化取版不适用（缺省按 HEAD 处理）
	if name != "" && opts.Version != "" && !isHeadInput(opts.Version) && FactoryModules[name] {
		return res, fmt.Errorf("%s 是出厂模块（随模板演进，不适用版本 %s）——安装/升级出厂模块请指向模板仓本身", name, opts.Version)
	}
	// 目录索引形态（无模块名）也不适用版本：整仓 tag 已退役
	if name == "" && opts.Version != "" && !isHeadInput(opts.Version) {
		return res, fmt.Errorf("整仓 tag 已退役：--version 不再用于取目录源（模块版本是各模块自己的 tag），请用缺省分支或 --source 指本地 clone")
	}

	// 取版目标：显式版本归一；缺省取最新正式发布版（无发布版指路 HEAD）；
	// HEAD/出厂模块/目录索引形态取默认分支当前内容（每次重拉）。
	// 版本发现只调一次 Tags：缺省 latest 判定与发布列表对拍复用同一份结果。
	explicitHead := isHeadInput(opts.Version)
	head := opts.Version == "" || explicitHead
	version := ""
	var tags []string // 市场源的模块版本列表（缺省形态下发现一次，对拍复用）
	if !head {
		_, v, _, err := modver.Normalize(name, opts.Version)
		if err != nil {
			return res, err
		}
		version = v
	} else if !explicitHead && name != "" && !FactoryModules[name] {
		tagsFound, err := modver.Tags(remote, name)
		if err != nil {
			return res, err
		}
		tags = tagsFound
		latest := modver.Latest(tags)
		if latest == "" {
			return res, fmt.Errorf("模块 %s 尚无发布版本（市场仓没有 %s/v* tag）——用 --version HEAD 安装当前主干内容", name, name)
		}
		head = false
		version = latest
	}

	if head {
		dir, err := cloneToCache(remote, opts.CacheDir, name, "", true)
		if err != nil {
			return res, err
		}
		res.Dir = dir
		res.Ref, _ = modver.HeadSHA(dir)
		declVersion, err := declaredVersion(dir, name)
		if err != nil {
			return res, err
		}
		res.Version = declVersion
		return res, nil
	}

	// 模块版本：发布列表对拍（缺省形态下复用上面的发现结果）→ 按模块 tag 浅克隆缓存
	if tags == nil {
		tagsFound, err := modver.Tags(remote, name)
		if err != nil {
			return res, err
		}
		tags = tagsFound
	}
	if !containsString(tags, version) {
		return res, fmt.Errorf("市场源 %s 没有模块 %s 的版本 %s（可用版本: %s）——整仓 tag 已退役，模块版本是模块自己的 tag（%s）；或用 --version HEAD 安装当前主干内容",
			remote, name, version, joinVersions(tags), modver.Tag(name, version))
	}
	dir, err := cloneToCache(remote, opts.CacheDir, name, version, false)
	if err != nil {
		return res, err
	}
	res.Dir = dir
	res.Ref = modver.Tag(name, version)
	res.Version = version
	return res, nil
}

// cloneToCache 远端浅克隆到缓存目录：tag 形态（version 非空且 force=false）
// 缓存命中即复用（tag 不可变——零克隆）；HEAD 形态（force=true）每次重拉
// （HEAD 移动）。version 为空时按默认分支克隆。
func cloneToCache(remote, cacheDir, name, version string, force bool) (string, error) {
	cache, err := cacheRoot(cacheDir)
	if err != nil {
		return "", err
	}
	dst := cacheDirOf(cache, remote, name, version)
	if !force && version != "" {
		if _, err := os.Stat(dst); err == nil {
			return dst, nil // tag 缓存命中（tag 不可变——零克隆）
		}
	}

	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	args := []string{"clone", "--depth", "1", "--quiet"}
	if version != "" {
		args = append(args, "--branch", modver.Tag(name, version))
	}
	args = append(args, remote, dst)
	cmd := exec.Command("git", args...)
	// 远端需要鉴权而本机没有凭据时，git 会停下等人输入，命令就此挂住；
	// 禁用后取不到凭据直接失败（环境变量同名时以最后一个为准，与 upmod
	// 市场源补取的处理同款）。
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		hint := "检查网络/代理（github 直连不稳时先配代理）——或用 --source 指本地市场仓 clone 路径"
		if runtime.GOOS == "windows" {
			hint = strings.ReplaceAll(hint, "本地市场仓 clone 路径", "本地市场仓 clone 路径")
		}
		return "", fmt.Errorf("远端拉取失败（%s）: %w\n%s", remote, err, hint+"\n"+string(out))
	}
	return dst, nil
}

// ExportSubtree 把仓 repoDir 里 ref 处的 path 子树（git archive 的 tar 流）
// 解包到 dst——不在源仓留任何痕迹（工作区与 index 零写入）。
func ExportSubtree(repoDir, ref, path, dst string) error {
	cmd := exec.Command("git", "-C", repoDir, "archive", "--format=tar", ref, path)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git archive 失败: %w", err)
	}
	prefix := strings.TrimSuffix(path, "/") + "/"
	tr := tar.NewReader(out)
	decodeErr := func() error {
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return fmt.Errorf("读 archive 流失败: %w", err)
			}
			name := h.Name
			if !strings.HasPrefix(name, prefix) && name != strings.TrimSuffix(path, "/") {
				continue // archive 只含 path 子树，防御性跳过其它条目
			}
			rel := h.Name
			if strings.HasPrefix(rel, "./") {
				rel = strings.TrimPrefix(rel, "./")
			}
			if rel == "" || rel == strings.TrimSuffix(path, "/") {
				continue
			}
			target := filepath.Join(dst, filepath.FromSlash(rel))
			if !strings.HasPrefix(target, filepath.Clean(dst)+string(os.PathSeparator)) {
				return fmt.Errorf("archive 条目 %q 越界（拒绝解包）", h.Name)
			}
			switch h.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(target, 0o755); err != nil {
					return err
				}
			case tar.TypeReg:
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return err
				}
				f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode)&0o777)
				if err != nil {
					return err
				}
				if _, err := io.Copy(f, tr); err != nil {
					_ = f.Close()
					return err
				}
				if err := f.Close(); err != nil {
					return err
				}
			default:
				return fmt.Errorf("archive 条目 %q 非常规文件（暂不支持解包该类型）", h.Name)
			}
		}
	}()
	waitErr := cmd.Wait()
	if decodeErr != nil {
		return decodeErr
	}
	if waitErr != nil {
		return fmt.Errorf("git archive 失败: %w", waitErr)
	}
	return nil
}

// declaredVersion 源 dir 下模块声明里的 version（无声明或无模块名为空串）。
// 声明解析失败（未知键/坏 TOML 等）上抛——吞掉会装出空版本基线。
func declaredVersion(dir, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	meta, err := LoadModuleMeta(filepath.Join(dir, "modules", name))
	if err != nil {
		return "", err
	}
	if meta == nil {
		return "", nil
	}
	return meta.Version, nil
}

// localModuleTags 本地仓里模块已发布的版本列表（去 v，升序；读不了为空）。
func localModuleTags(repoDir, name string) []string {
	tags, err := modver.Tags(repoDir, name)
	if err != nil {
		return nil
	}
	return tags
}

// revParseCommit ref 指向的提交（ref 不存在时返回空串）。
func revParseCommit(repoDir, ref string) (string, error) {
	out, err := exec.Command("git", "-C", repoDir, "rev-parse", ref+"^{commit}").CombinedOutput()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// joinVersions 版本列表逗号连接（报错文案用）。
func joinVersions(versions []string) string {
	if len(versions) == 0 {
		return "（无）"
	}
	return strings.Join(versions, ", ")
}

// containsString 列表含字符串。
func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
