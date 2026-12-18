package newmod

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// migrationNameRe 迁移说明段规则：小写蛇形（登记名为「序号_模块_说明」，
// 说明段字母开头，下划线分段且不连续）。
var migrationNameRe = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// templateModules 模板自带模块（迁移由模板维护，升级会覆盖；项目侧登记须显式放行）。
var templateModules = map[string]bool{"account": true, "audit": true, "system": true}

// marketMarkers 市场成品模块的安装标记文件（命中即市场模块，迁移回市场仓维护）。
var marketMarkers = []string{".mooth-install.toml", ".mooth-module.toml"}

// AddMigrationOptions add-migration 命令参数。
type AddMigrationOptions struct {
	Module              string // 目标模块名（须已存在）
	Name                string // 迁移说明段：小写蛇形（登记名 = 序号_模块_说明）
	Model               string // --model 结构体名（可选；提供时须为模块 internal/model 已声明的类型）
	Comment             string // 迁移注释（登记块与 Up 函数注释）
	Checksum            string // 迁移 checksum（约定填引入它的模板版本号）
	AllowTemplateModule bool   // 维护模板自带模块（account/audit/system）时显式放行
	ModulesDir          string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddMigrationResult add-migration 产物（登记名与落点信息，供命令层提示）。
type AddMigrationResult struct {
	Name                string // 完整登记名：序号_模块_说明
	Seq                 int    // 本次分配的序号（模块内既有最大序号 +1）
	UpFunc, MigratePath string // Up 函数名；登记落点（模块 migrate.go）
	BaselineNotice      bool   // 模块尚无任何具名迁移时置位（命令层提示基线闭包仍并行）
}

// AddMigration 给既有模块追加具名版本化迁移（forward-only：每条仅在账本
// schema_migrations 无记录时执行一次）。登记名按「序号_模块_说明」组装——
// 序号模块内递增（新表/索引一律追加新编号，不回填既有迁移）、说明全局不复用；
// 登记块与 Up 函数落模块 migrate.go。守卫链全部先于任何写盘，拒绝路径不覆盖、
// 不续号：说明段格式 → 模块存在 → migrate.go 在位 → V4 形态 → 模型声明
// （--model 提供时才校验）→ 模板版本能力探针 → 模板自带模块（无旗标）→
// 市场模块 → 说明重复 → 登记名全局唯一 → Up 函数名冲突。
func AddMigration(opts AddMigrationOptions) (*AddMigrationResult, error) {
	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	projectRoot := filepath.Dir(dir)

	if !migrationNameRe.MatchString(opts.Name) {
		return nil, fmt.Errorf("迁移名 %q 非法：须为小写蛇形说明段（小写字母开头，字母数字与单下划线分段，如 add_status_index）", opts.Name)
	}

	root := filepath.Join(dir, opts.Module)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）", opts.Module, root)
	}
	migratePath := filepath.Join(root, "migrate.go")
	if _, err := os.Stat(migratePath); err != nil {
		return nil, fmt.Errorf("模块 %s 缺少 migrate.go（具名版本化迁移登记落该文件；模块须由 mooth new-module 创建）", opts.Module)
	}
	// V3 形态前置拒绝：任何登记/落盘之前拦截（与增量命令同款门禁）
	if err := EnsureV4Module(root); err != nil {
		return nil, err
	}
	// --model 可选：提供时才校验结构体已在模块模型包声明
	if opts.Model != "" && !modelStructExists(root, opts.Model) {
		return nil, fmt.Errorf("模型 %s 不存在于 %s/internal/model（--model 须为模块模型包已声明的结构体；先补模型定义）", opts.Model, root)
	}
	if !registrySupportsVersioned(projectRoot) {
		return nil, fmt.Errorf("当前模板不含具名版本化迁移（registry.RegisterMigrationVersioned）——需 v0.5.6 起的模板，先执行 mooth upgrade-template")
	}
	if templateModules[opts.Module] && !opts.AllowTemplateModule {
		return nil, fmt.Errorf("模板自带模块 %s 的迁移由模板维护（升级会覆盖）——项目扩展数据落自有模块；维护模板自身请加 --allow-template-module", opts.Module)
	}
	if isMarketModule(root) {
		return nil, fmt.Errorf("市场模块 %s 的迁移由市场仓维护（升级会覆盖）——变更请回市场仓提交，勿在本项目登记", opts.Module)
	}
	if hasRegisteredName(root, opts.Name) {
		return nil, fmt.Errorf("说明 %s 已登记为 %s——forward-only 不覆盖、不续号；新动作用新的说明段",
			opts.Name, registeredName(root, opts.Name))
	}
	seq, err := nextMigrationSeq(root, opts.Module)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%04d_%s_%s", seq, opts.Module, opts.Name)
	if file, ok := findGlobalName(dir, name); ok {
		return nil, fmt.Errorf("迁移名 %s 全局唯一冲突：已登记于 %s（登记名是账本记录主键；换新说明即换名）", name, file)
	}
	upFn := upFuncName(opts.Name)
	if upFuncExists(root, upFn) {
		return nil, fmt.Errorf("Up 函数名 %s 已存在（不覆盖；换新说明即换函数名）", upFn)
	}

	// 生成环节（登记块 + Up 函数骨架落盘）另行接入；此处守卫已全部通过，零写盘
	return nil, fmt.Errorf("add-migration: 生成尚未实现")
}

// goFiles 目录下 .go 文件（非递归、排除 _test.go，字母序）。
func goFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	sort.Strings(out)
	return out
}

// moduleRootGoFiles 模块根包 .go 文件（非递归、非 _test.go）——迁移登记与
// Up 函数声明都落模块根包（migrate.go），子包不参与扫描。
func moduleRootGoFiles(moduleDir string) []string {
	return goFiles(moduleDir)
}

// registeredNameRe 同说明已登记匹配：引号内「序号_模块_说明」全形态（序号
// 任意位——同说明即冲突，与序号无关）；捕获组为完整登记名（报错点名用）。
func registeredNameRe(module, name string) *regexp.Regexp {
	return regexp.MustCompile(`"(\d+_` + regexp.QuoteMeta(module) + `_` + regexp.QuoteMeta(name) + `)"`)
}

// registeredName 模块根包已登记的同说明迁移全名（空串 = 未登记）；非注释行
// 匹配（注释掉的旧登记不算在册）。
func registeredName(moduleDir, name string) string {
	re := registeredNameRe(filepath.Base(moduleDir), name)
	for _, path := range moduleRootGoFiles(moduleDir) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "//") {
				continue
			}
			if m := re.FindStringSubmatch(line); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// hasRegisteredName 模块根包已登记同说明迁移（非注释行含引号内的
// 「序号_模块_说明」形态）。
func hasRegisteredName(moduleDir, name string) bool {
	return registeredName(moduleDir, name) != ""
}

// nextMigrationSeq 模块内下一个迁移序号：既有登记（`Name: "NNNN_<模块>_`）
// 最大序号 +1，无则 1（序号按模块各起）。
func nextMigrationSeq(moduleDir, module string) (int, error) {
	re := regexp.MustCompile(`Name:\s*"(\d{4})_` + regexp.QuoteMeta(module) + `_`)
	next := 1
	for _, path := range moduleRootGoFiles(moduleDir) {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("读 %s 失败: %w", path, err)
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			n, convErr := strconv.Atoi(m[1])
			if convErr != nil {
				continue
			}
			if n >= next {
				next = n + 1
			}
		}
	}
	return next, nil
}

// findGlobalName modules 子树查找同名登记（WalkDir 递归，非测试 .go，
// `Name: "<name>"` 命中）：登记名是账本记录主键，任何文件占用即冲突。
// 扫描根即目标 modules 目录（与登记落盘同一棵树）；返回其上级目录的相对
// 路径（报错点名用，缺省形态即 modules/...）。
func findGlobalName(modulesDir, name string) (string, bool) {
	re := regexp.MustCompile(`Name:\s*"` + regexp.QuoteMeta(name) + `"`)
	var found string
	walkErr := filepath.WalkDir(modulesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil // 单文件读取失败跳过，不阻断全局扫描
		}
		if re.Match(data) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if walkErr != nil || found == "" {
		return "", false
	}
	if rel, relErr := filepath.Rel(filepath.Dir(modulesDir), found); relErr == nil {
		return rel, true
	}
	return found, true
}

// upFuncName 迁移 Up 函数名：migrate<Pascal>（说明段帕斯卡拼接，先例
// migrateDomainLogsCreatedAtIndex）。
func upFuncName(desc string) string {
	return "migrate" + TopicPascal(desc)
}

// upFuncExists 模块根包已声明该 Up 函数（顶层 `func <fn>(` 命中）。
func upFuncExists(moduleDir, fn string) bool {
	re := regexp.MustCompile(`(?m)^func ` + regexp.QuoteMeta(fn) + `\(`)
	for _, path := range moduleRootGoFiles(moduleDir) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if re.Match(data) {
			return true
		}
	}
	return false
}

// modelStructExists 模块模型包已声明该结构体（internal/model/*.go 非测试，
// `^type <Struct> struct` 命中；仅 *_test.go 声明不算）。
func modelStructExists(moduleDir, structName string) bool {
	if structName == "" {
		return false
	}
	re := regexp.MustCompile(`(?m)^type ` + regexp.QuoteMeta(structName) + ` struct\b`)
	for _, path := range goFiles(filepath.Join(moduleDir, "internal", "model")) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if re.Match(data) {
			return true
		}
	}
	return false
}

// registrySupportsVersioned 模板 registry 已具具名版本化迁移登记位
// （func RegisterMigrationVersioned( 声明在）——v0.5.6 起的模板形态。
func registrySupportsVersioned(projectRoot string) bool {
	data, err := os.ReadFile(filepath.Join(projectRoot, "internal", "registry", "registry.go"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "func RegisterMigrationVersioned(")
}

// isMarketModule 市场成品模块（安装标记文件在）：其迁移随市场仓版本，
// 本项目侧登记会被升级覆盖。
func isMarketModule(moduleDir string) bool {
	for _, marker := range marketMarkers {
		if _, err := os.Stat(filepath.Join(moduleDir, marker)); err == nil {
			return true
		}
	}
	return false
}
