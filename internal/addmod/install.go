// Package addmod 成品模块安装器：从本地市场仓（完整模板同构仓）抽取
// modules/<name> 子树落盘到目标模板仓并接线（清单重生成+配置段追加）。
// 安装器不触碰目标仓任何既有模块文件——守卫/登录闸反转随模块 Register
// 的注入位自动生效（段反转设计红利）。
package addmod

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/newmod"
)

// moduleVarRe V4 模块根包的生命周期实例标记（与 newmod 清单扫描同口径）。
var moduleVarRe = regexp.MustCompile(`(?m)^var Module \w+\.IModule`)

// Options 安装参数。
type Options struct {
	Name   string // 模块名（市场仓 modules/<name>）
	Source string // 本地市场仓路径（完整模板同构 clone；远端形态后续版本）
	// ModulesDir 目标 modules 目录；空串按 newmod.DefaultModulesDir（cwd 模板根）。
	ModulesDir string
	// ConfigPath 目标配置文件路径；空串按 storage/config/config.toml（cwd 模板根）。
	ConfigPath string
	// Remote 市场仓远端（空=github.com/gomooth/modules；--source 优先级最高）
	Remote string
	// Version 模块版本取版（空=缺省取最新发布版；"HEAD"=默认分支当前内容）
	Version string
	// CacheDir 远端克隆缓存目录（空=~/.mooth/market；测试注入）
	CacheDir string
	// Resolved 已解析的取版结果（升级链传入——跳过 Resolve 零网络；nil=按
	// 其余字段现场解析）
	Resolved *Resolved
}

// Install 安装成品模块：取版解析（缺省最新发布版）→ 源校验（子树存在+V4
// 标记）→ 目标幂等校验 → 子树复制 → 配置段追加 → 清单重生成。
func Install(opts Options) error {
	if opts.Name == "" {
		return fmt.Errorf("name 必填")
	}

	// 取版解析（升级链传入 Resolved 直通；Temp 目录用完即清）——安装的
	// 后续步骤统一用 res.Dir 本地路径
	res, err := Resolve(opts)
	if err != nil {
		return err
	}
	if res.Temp {
		defer os.RemoveAll(res.Dir)
	}
	if !isValidName(opts.Name) {
		return fmt.Errorf("非法模块名 %q（小写字母/数字，字母开头）", opts.Name)
	}

	moduleRoot := filepath.Join(res.Dir, "modules", opts.Name)
	if _, err := os.Stat(moduleRoot); err != nil {
		return fmt.Errorf("市场源 %s 缺少 modules/%s（检查 --source 路径或版本）: %w", res.Dir, opts.Name, err)
	}
	// V4 形态校验（var Module 标记——清单扫描会找它，缺标记=装完清单不接线）
	moduleGo, err := os.ReadFile(filepath.Join(moduleRoot, "module.go"))
	if err != nil {
		return fmt.Errorf("市场源 modules/%s 缺少 module.go: %w", opts.Name, err)
	}
	if !moduleVarRe.Match(moduleGo) {
		return fmt.Errorf("市场源 modules/%s 非 V4 生命周期形态（缺 var Module 标记）——拒绝安装", opts.Name)
	}

	modulesDir := opts.ModulesDir
	if modulesDir == "" {
		modulesDir = newmod.DefaultModulesDir
	}

	// 特征对拍闸（先于一切落盘）：模块声明所需模板仓能力，缺失即拒绝
	// （升级模板后重装），杜绝装完编译红
	targetRoot := filepath.Dir(modulesDir)
	if meta, err := LoadModuleMeta(moduleRoot); err != nil {
		return fmt.Errorf("读模块元数据失败: %w", err)
	} else if meta != nil && len(meta.Requires) > 0 {
		missing, err := CheckFeatures(targetRoot, meta.Requires)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return fmt.Errorf("目标模板仓缺少本模块所需能力（%s）——先升级模板仓再安装:\n  缺失: %s", opts.Name, strings.Join(missing, "\n        "))
		}
	}

	// 三方依赖检测：模块引入而目标 go.mod 未声明的包——报错指路 go get
	//（不自动拉取——网络形态保守；零新依赖模块常态空过）
	goModPath := filepath.Join(targetRoot, "go.mod")
	if missing, err := CheckThirdParty(moduleRoot, goModPath); err == nil && len(missing) > 0 {
		return fmt.Errorf("模块引入了目标仓未声明的依赖——先执行:\n  go get %s", strings.Join(missing, " \n  go get "))
	}

	dstDir := filepath.Join(modulesDir, opts.Name)
	if _, err := os.Stat(dstDir); err == nil {
		return fmt.Errorf("目标仓已存在 modules/%s——重复安装拒绝（如需重装先 remove-module）", opts.Name)
	}
	if _, err := os.Stat(modulesDir); err != nil {
		return fmt.Errorf("目标 %s 不存在（请在模板仓根目录执行）: %w", modulesDir, err)
	}

	// 子树复制（同构 module path——零 import 重写）；后续步骤失败即回滚
	// 子树并重生成清单（清单由树派生——删树重扫即安装前形态；清单若已
	// 写入新模块接线而树被删，残留 import 会留下编译破坏的半装态）
	if err := copyTree(moduleRoot, dstDir); err != nil {
		return fmt.Errorf("复制模块子树失败: %w", err)
	}
	// 回滚错误逐项上抛（与升级链恢复口径一致）：吞错会把「树已删、清单
	// 仍接线」的编译破坏半装态藏进使用者盲区
	rollback := func() error {
		return errors.Join(os.RemoveAll(dstDir), newmod.RegenManifest(modulesDir))
	}

	// 装时基线戳记（升级链地基：判脏与破坏闸对拍基准；在基线文件随子树
	// 落盘，失败回滚随子树自含）
	if err := stampBaseline(res, opts.Name, moduleRoot, dstDir); err != nil {
		return rollbackJoin(fmt.Errorf("写装时基线失败: %w", err), rollback())
	}

	// 清单重生成先于配置段追加（段殿后）：任何前置步骤失败时段未写入，
	// 目标仓零残留；段自身写失败由 appendConfigSection 截断自恢复
	if err := newmod.RegenManifest(modulesDir); err != nil {
		return rollbackJoin(fmt.Errorf("重生成模块清单失败: %w", err), rollback())
	}

	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = filepath.Join("storage", "config", "config.toml")
	}
	if err := appendConfigSection(opts.Name, configPath); err != nil {
		return rollbackJoin(fmt.Errorf("追加配置段失败: %w", err), rollback())
	}
	return nil
}

// rollbackJoin 回滚结果并轨：回滚成功只报原错误；回滚失败与原错误
// errors.Join 上抛——须显式交代目标仓可能残留半装态（子树删除或清单
// 重生成受阻），让使用者能手工核对而非留一个静默的编译破坏现场。
func rollbackJoin(cause, rerr error) error {
	if rerr == nil {
		return cause
	}
	return errors.Join(cause, fmt.Errorf("回滚失败（目标仓可能残留半装态，请手工核对 modules 下子树与 modules.go 清单）: %w", rerr))
}

// defaultSectionBlock 模块缺省配置段模板（appendConfigSection 与升级
// 预演的「新增键」预告共用——单一权威）。
func defaultSectionBlock(name string) string {
	return fmt.Sprintf(`
[modules.%s]
# db_connect = "platform"      # 数据库连接名（缺省 platform）
# strict = true                # 未登记路由拦截（fail-secure 缺省）；false=放行+告警
`, name)
}

// DefaultSectionKeys 缺省段声明的配置键（键序确定——升级预演预告用）。
func DefaultSectionKeys() []string {
	var keys []string
	for _, raw := range strings.Split(defaultSectionBlock("x"), "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "#") {
			continue
		}
		text := strings.TrimSpace(strings.TrimPrefix(line, "#"))
		if k, _, ok := strings.Cut(text, "="); ok {
			if key := strings.TrimSpace(k); key != "" {
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// FactoryModules 模板出厂模块名单（单一权威：安装链的配置段豁免与
// 升级链的出厂指路共用）。出厂模块随模板仓演进、不由市场安装形态
// 管理——remove 后 add-module 重装（路径可达）时安装器对其配置段
// 零追加（出厂模块无独立段亦可运行——段说明由模板配置自行演进）。
var FactoryModules = map[string]bool{
	"account": true,
	"audit":   true,
	"example": true,
	"system":  true,
}

// appendConfigSection 向配置文件追加模块段（幂等：段已存在跳过）。
func appendConfigSection(name, path string) error {
	if FactoryModules[name] {
		return nil // 出厂名零追加（段说明由模板配置承载与演进）
	}
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 无本地配置（fresh clone 未建）——安装器零动作
		}
		return err
	}
	section := fmt.Sprintf("\n[modules.%s]\n", name)
	if strings.Contains(string(content), section) {
		return nil
	}
	// 写前记原大小：追加中途失败（半写段）时截断恢复，段零残留
	origSize := int64(len(content))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(defaultSectionBlock(name)); err != nil {
		if terr := os.Truncate(path, origSize); terr != nil {
			return fmt.Errorf("写段失败且截断恢复失败（文件可能残留半段，须手工检查）: %w / %v", err, terr)
		}
		return err
	}
	return nil
}

// copyTree 递归复制目录树。
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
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
	_, err = io.Copy(out, in)
	return err
}

// IsValidName 模块名合法（升级链与安装链共用的同口径校验）。
func IsValidName(name string) bool {
	return isValidName(name)
}

// isValidName 模块名合法（与 newmod 同口径：小写字母/数字，字母开头）。
func isValidName(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9' && i > 0) {
			continue
		}
		return false
	}
	return name[0] >= 'a' && name[0] <= 'z'
}
