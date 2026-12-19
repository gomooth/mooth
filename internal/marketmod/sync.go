package marketmod

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
)

// Options 基线同步参数。
type Options struct {
	Remote     string                  // 上游远端；空 = .mooth/market.toml 的 upstream
	Ref        string                  // 分支/tag；空 = 默认分支
	MarketRoot string                  // 市场仓根；空 = cwd
	Verify     func(root string) error // 验证器；nil = DefaultVerify（tidy+build+test）
	Out        io.Writer               // 报告输出；空 = os.Stdout
	DryRun     bool                    // 预演形态：零写盘
}

func (o Options) stdout() io.Writer {
	if o.Out != nil {
		return o.Out
	}
	return os.Stdout
}

func (o Options) root() string {
	if o.MarketRoot != "" {
		return o.MarketRoot
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

// Sync 基线同步闭环：前置守卫（市场形态+干净树）→ 克隆上游 → 分类（违例
// 即中止零写盘）→ dry-run 预演出口 → 落盘（覆盖+删除）→ 清单重生成 →
// 验证（tidy+build+test）→ 锚自检 → 单提交收齐基线与 pin 推进。
// 验证/锚自检失败：文件已落盘保留现场、无提交；修复后重跑或
// git clean -fd && git checkout -- . 重置后重跑。
func Sync(opts Options) error {
	root := opts.root()

	meta, err := LoadMarketMeta(root)
	if err != nil {
		return err
	}
	if meta == nil {
		return fmt.Errorf("当前目录非市场仓形态（缺 %s）——sync-market 须在市场仓根执行", metaFile)
	}
	if err := ensureServerAPI(root); err != nil {
		return err
	}
	remote := opts.Remote
	if remote == "" {
		remote = meta.Upstream
	}
	if remote == "" {
		return fmt.Errorf("上游远端未指定（--remote 或 %s 的 upstream）", metaFile)
	}
	clean, err := IsClean(root)
	if err != nil {
		return err
	}
	if !clean {
		return fmt.Errorf("市场仓工作树不干净（提交/暂存跟踪改动，散落物 gitignore 或 git clean）——处理后重跑")
	}

	// 克隆上游（临时目录，全程 defer 清理）
	tmp, err := os.MkdirTemp("", "mooth-sync-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	clone := filepath.Join(tmp, "upstream")
	if err := CloneUpstream(remote, opts.Ref, clone); err != nil {
		return err
	}

	marketTracked, err := TrackedFiles(root)
	if err != nil {
		return err
	}
	cloneTracked, err := TrackedFiles(clone)
	if err != nil {
		return err
	}
	plan, violations := Classify(marketTracked, cloneTracked, meta)
	if len(violations) > 0 {
		fmt.Fprintf(opts.stdout(), "❌ 基线分类违例（中止，零写盘）:\n")
		for _, v := range violations {
			fmt.Fprintf(opts.stdout(), "  - %s\n", v)
		}
		return fmt.Errorf("分类违例 %d 条（详见上方报告）", len(violations))
	}

	// 落盘集：基线 Copies + 派生（go.mod/go.sum 拷贝模板仓版，tidy 适配在后；
	// 克隆侧缺失的派生文件跳过）
	applied := make([]string, 0, len(plan.Copies)+len(plan.Derived))
	applied = append(applied, plan.Copies...)
	for _, p := range plan.Derived {
		if _, err := os.Stat(filepath.Join(clone, p)); err == nil {
			applied = append(applied, p)
		}
	}

	if opts.DryRun {
		dryRunReport(opts.stdout(), plan, applied)
		return nil
	}

	// 旧布局迁移：市场元数据与索引搬入 .mooth/（先于拷贝循环——后续
	// writeMeta 落新位；dry-run 已在上一步返回，预演零写盘）
	if err := migrateLegacyLayout(root, meta); err != nil {
		return fmt.Errorf("旧布局迁移失败（现场已保留；重跑幂等续迁，或重置: git clean -fd && git checkout -- .）: %w", err)
	}

	fmt.Fprintf(opts.stdout(), "将覆盖 %d 文件 / 删除 %d 文件（含派生；清单走重生成）\n",
		len(applied), len(plan.Deletions))
	for _, p := range applied {
		if err := copyFile(filepath.Join(clone, p), filepath.Join(root, p)); err != nil {
			return fmt.Errorf("覆盖基线文件 %s 失败: %w", p, err)
		}
	}
	for _, p := range plan.Deletions {
		err := os.Remove(filepath.Join(root, p))
		if err != nil && os.IsNotExist(err) {
			// 迁移刚搬走的旧落点（如未入 overlay 清单的 .mooth-index.toml）：
			// 目标已不在盘上即已达成删除，跳过继续——中止只会卡死在迁移的
			// 既成事实上
			fmt.Fprintf(opts.stdout(), "🗑 %s 已不存在，跳过\n", p)
		} else if err != nil {
			return fmt.Errorf("删除基线残留 %s 失败: %w", p, err)
		} else {
			fmt.Fprintf(opts.stdout(), "🗑 删除 %s\n", p)
		}
		// 索引同步撤除（盘上删除不动索引）：残留会让验证阶段读 git ls-files
		// 的守护测试必失败、同步链中断。只动索引不触盘上；--ignore-unmatch
		// 容错未跟踪路径
		if _, err := runGit(root, "rm", "--cached", "--ignore-unmatch", "--quiet", "--", p); err != nil {
			return fmt.Errorf("撤除 %s 的索引跟踪失败: %w", p, err)
		}
	}

	// 清单重生成（生成物恒经 regen 产生，不走拷贝）
	if err := newmod.RegenManifest(filepath.Join(root, "modules")); err != nil {
		return fmt.Errorf("清单重生成失败（现场已保留；重置: git clean -fd && git checkout -- .）: %w", err)
	}

	// 验证（tidy+build+test；可注入）
	verify := opts.Verify
	if verify == nil {
		verify = DefaultVerify
	}
	if err := verify(root); err != nil {
		return fmt.Errorf("同步后验证失败（文件已落盘保留现场、无提交；修复后重跑，或重置: git clean -fd && git checkout -- .）: %w", err)
	}

	// 锚自检：模块能力声明对拍自身树（=「声称支持的最低基线」被守护）
	missing, err := CheckAnchors(root)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		fmt.Fprintf(opts.stdout(), "❌ 锚自检缺失（模块能力声明与基线不符，无提交）:\n")
		for _, m := range missing {
			fmt.Fprintf(opts.stdout(), "  - %s\n", m)
		}
		return fmt.Errorf("锚自检缺失 %d 条（详见上方报告；修复后重跑，或重置: git clean -fd && git checkout -- .）", len(missing))
	}

	// 落提交（单次收齐）：先推进 pin 再 CommitPaths——add -u 捕获基线
	// 修改/删除与元数据推进；newPaths 只列市场仓原本不存在的新基线文件
	// （含派生与生成物——新市场首同步 modules.go 不得留未跟踪）
	head, err := HeadSHA(clone)
	if err != nil {
		return err
	}
	if err := writeMeta(root, meta, head); err != nil {
		return err
	}
	marketSet := make(map[string]bool, len(marketTracked))
	for _, p := range marketTracked {
		marketSet[p] = true
	}
	var newPaths []string
	for _, p := range applied {
		if !marketSet[p] {
			newPaths = append(newPaths, p)
		}
	}
	for _, p := range plan.Generated {
		if !marketSet[p] {
			newPaths = append(newPaths, p)
		}
	}
	// 旧布局迁移的新落点（元数据/索引/.gitignore 白名单）显式收编进同一
	// 提交——git add -u 捕不到未跟踪新文件
	newPaths = append(newPaths, migrationNewPaths(root, marketSet)...)
	committed, err := CommitPaths(root, "feat(sync): 基线推进至 "+shortSHA(head), uniquePaths(newPaths))
	if err != nil {
		return err
	}
	if !committed {
		fmt.Fprintln(opts.stdout(), "✅ 基线无变化，已是该版本")
		return nil
	}
	fmt.Fprintf(opts.stdout(), "✅ 基线推进至 %s（单提交收齐；push 与 tag 由你执行）\n", shortSHA(head))
	return nil
}

// CheckAnchors 锚自检：汇总全部模块声明标记的 requires 对拍
// 市场树自身（无声明模块跳过）。空 = 全过。
func CheckAnchors(marketRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(marketRoot, "modules"))
	if err != nil {
		return nil, fmt.Errorf("读模块目录失败（须在仓根执行）: %w", err)
	}
	var missing []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		meta, err := addmod.LoadModuleMeta(filepath.Join(marketRoot, "modules", e.Name()))
		if err != nil {
			return nil, err
		}
		if meta == nil || len(meta.Requires) == 0 {
			continue
		}
		m, err := addmod.CheckFeatures(marketRoot, meta.Requires)
		if err != nil {
			return nil, err
		}
		missing = append(missing, m...)
	}
	return missing, nil
}

// dryRunReport 预演报告（覆盖含派生 / 删除 / 生成三类清单，零写盘）。
func dryRunReport(w io.Writer, plan SyncPlan, applied []string) {
	fmt.Fprintf(w, "（dry-run 预演——零写盘）\n")
	fmt.Fprintf(w, "将覆盖 %d 文件（基线 + 派生，tidy 适配在后）:\n", len(applied))
	for _, p := range applied {
		fmt.Fprintf(w, "  %s\n", p)
	}
	fmt.Fprintf(w, "将删除 %d 文件:\n", len(plan.Deletions))
	for _, p := range plan.Deletions {
		fmt.Fprintf(w, "  %s\n", p)
	}
	fmt.Fprintf(w, "生成物走清单重生成: %v\n", plan.Generated)
}

// ensureServerAPI go.mod module 行须为 server-api（市场仓同构形态）。
func ensureServerAPI(root string) error {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return fmt.Errorf("读 go.mod 失败（须在仓根执行）: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			if strings.TrimSpace(strings.TrimPrefix(line, "module ")) == "server-api" {
				return nil
			}
			return fmt.Errorf("非市场仓形态（go.mod module 应为 server-api）")
		}
	}
	return fmt.Errorf("go.mod 缺 module 声明")
}

// baselineLineRe baseline 行定位（手术式重写的靶行）。
var baselineLineRe = regexp.MustCompile(`(?m)^baseline\s*=\s*"[^"]*"\s*$`)

// writeMeta 推进 .mooth/market.toml 的 baseline——手术式重写：只替换
// baseline 行，其余字节（含用户注释与手写排版）原样保留。缺 baseline 行
// 或命中数≠1（如多行字符串内藏伪 baseline 行）均视为文件异常报错中止
// ——绝不静默替换多处；文件不存在（首写）落带注释的规范模板。
func writeMeta(root string, meta *MarketMeta, baseline string) error {
	if err := os.MkdirAll(filepath.Join(root, moothpaths.Dir), 0o755); err != nil {
		return err
	}
	path := filepath.Join(root, metaFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		tmpl := fmt.Sprintf(`# 市场仓基线元数据（mooth sync-market 独占维护）
# overlay = 市场自有路径/目录前缀——同步永不触碰；新增自有跟踪文件先进此清单
upstream = %q
baseline = %q
overlay = []
`, meta.Upstream, baseline)
		return os.WriteFile(path, []byte(tmpl), 0o644)
	}
	src := string(data)
	matches := baselineLineRe.FindAllStringIndex(src, -1)
	if len(matches) != 1 {
		return fmt.Errorf("%s 的 baseline 行定位异常（命中 %d 处，应恰 1——多行字符串内藏伪行或文件损坏），中止不改写", metaFile, len(matches))
	}
	replaced := baselineLineRe.ReplaceAllLiteralString(src, `baseline = "`+baseline+`"`)
	return os.WriteFile(path, []byte(replaced), 0o644)
}

// copyFile 基线文件覆盖（MkdirAll + io.Copy + 模式位传播——镜像工具的
// 同构契约含可执行位：新文件落地取源模式，存量文件的模式变更也传播）。
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return os.Chmod(dst, info.Mode().Perm())
}

// shortSHA 提交短串（7 位）。
func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// uniquePaths 路径清单保序去重——提交收编的路径参数每个只列一次：拷贝计划
// 与迁移新落点可能撞名（上游跟踪了市场自留落点的罕见形态），重复路径会让
// git add 的语义含混。
func uniquePaths(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
