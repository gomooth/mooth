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
	"time"

	"github.com/gomooth/mooth/internal/anchor"
	"github.com/gomooth/mooth/internal/importfmt"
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
	Comment             string // 表注释（仅 --model 体的 AutoMigrateWithComment；空取结构体名）
	Checksum            string // 迁移 checksum（两轨约定：模板自带模块填引入它的模板版本号，项目模块填引入日期；空取当日 YYYYMMDD）
	AllowTemplateModule bool   // 维护模板自带模块（account/audit/system）时显式放行
	ModulesDir          string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddMigrationResult add-migration 产物（登记名与落点信息，供命令层提示）。
type AddMigrationResult struct {
	Name                string // 完整登记名：序号_模块_说明
	Seq                 int    // 本次分配的序号（模块内既有最大序号 +1）
	UpFunc, MigratePath string // Up 函数名；登记落点（模块 migrate.go）
	BaselineNotice      bool   // `--model` 的结构体未在基线 tables map 登记时置位（命令层据此提示；基线登记归 gen-repo，本命令不动基线 map）
}

// AddMigration 给既有模块追加具名版本化迁移（forward-only：每条仅在账本
// schema_migrations 无记录时执行一次）。登记名按「序号_模块_说明」组装——
// 序号模块内递增（新表/索引一律追加新编号，不回填既有迁移）、说明全局不复用；
// 登记块与 Up 函数落模块 migrate.go。守卫链全部先于任何写盘，拒绝路径不覆盖、
// 不续号：说明段格式 → 模块存在 → migrate.go 在位 → V4 形态 → 模型声明
// （--model 提供时才校验）→ 模板版本能力探针 → 模板自带模块（无旗标）→
// 市场模块 → 说明重复 → 登记名全局唯一 → Up 函数名冲突 → 形态守卫（分路径：
// 首条转换须基线登记行在位——new-module 产物形态；切片循环已在位——含 audit
// 等纯具名形态——只须 NOTE 追加锚）。
// 成功路径：首条做一次性双轨改造（基线闭包保留、其后插入具名切片循环块），
// 第二条起切片循环已在位即跳过、登记项只插 NOTE 追加锚前；Up 函数文件尾追加
// （缺省骨架返回 database.ErrMigrationSkipped 跳过哨兵——补齐业务前不记账、
// 每次启动重新参与，补齐后删除哨兵行；--model 生成 AutoMigrateWithComment
// 建表体）；import 与代码同一缓冲一次 importfmt 归位后单次写盘。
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
	file, ok, scanErr := findGlobalName(dir, name)
	if scanErr != nil {
		return nil, fmt.Errorf("迁移名 %s 全局唯一扫描失败: %w（登记名是账本记录主键，扫描不得漏文件；清点 %s 后重试）", name, scanErr, dir)
	}
	if ok {
		return nil, fmt.Errorf("迁移名 %s 全局唯一冲突：已登记于 %s（登记名是账本记录主键；换新说明即换名）", name, file)
	}
	upFn := upFuncName(opts.Name)
	if upFuncExists(root, upFn) {
		return nil, fmt.Errorf("Up 函数名 %s 已存在（不覆盖；换新说明即换函数名）", upFn)
	}

	// 守卫已全部通过——生成环节：读 migrate.go → 首条双轨改造 / 第二条起锚前
	// 插入 → Up 函数文件尾追加 → import 归位与格式化同一缓冲一次通过 → 单次写盘
	data, err := os.ReadFile(migratePath)
	if err != nil {
		return nil, fmt.Errorf("读 %s 失败: %w", migratePath, err)
	}
	src := string(data)
	checksum := opts.Checksum
	if checksum == "" {
		checksum = time.Now().Format("20060102")
	}
	entry := migrationEntryBlock(name, upFn, checksum)
	var buf string
	if strings.Contains(src, "[]registry.Migration{") {
		// 第二条起（含 audit 等纯具名形态——无基线闭包）：切片循环已在位即不重建，
		// 登记项插 NOTE 追加锚前（紧贴锚），import 不再动（log/slog 与 gorm 首条
		// 改造已归位或手写形态自带）。锚只在切片循环行之后找——头部注释里的锚
		// 提法不算数，循环后缺锚即报错。
		lines := strings.Split(src, "\n")
		loopIdx := -1
		for i, line := range lines {
			if strings.Contains(line, "[]registry.Migration{") {
				loopIdx = i
				break
			}
		}
		noteIdx := anchor.LineIndex(lines[loopIdx:], versionedNoteAnchor)
		if noteIdx < 0 {
			return nil, fmt.Errorf("%s 缺少追加锚 %q——第二条起登记项插该锚前；规则见 .claude/rules/versioned-migrations.md", migratePath, versionedNoteAnchor)
		}
		buf = insertBeforeLine(src, noteIdx+loopIdx, entry)
	} else {
		// 首条（转换路径）：须为 new-module 产物形态——基线登记行在位（纯具名
		// 形态无基线闭包、不经此路，走上面第二条快速通道）
		if anchor.LineIndex(strings.Split(src, "\n"), baselineRegisterLine) < 0 {
			return nil, fmt.Errorf("%s 缺少基线登记行 %s——双轨改造以此为锚（模块须为 mooth new-module 产物）；规则见 .claude/rules/versioned-migrations.md", migratePath, baselineRegisterLine)
		}
		// 首条：一次性双轨改造（基线闭包保留 + 具名切片循环）+ import 补齐
		buf = convertToTwoTrack(src, opts.Module, entry)
		buf = addImportsBeforeModelComment(buf, opts.Module, []string{"log/slog", "gorm.io/gorm"})
	}
	if !strings.HasSuffix(buf, "\n") {
		buf += "\n"
	}
	buf += "\n" + upFuncSkeleton(opts.Module, upFn, opts.Name, seq, opts.Model, opts.Comment) + "\n"
	if opts.Model != "" {
		buf = uncommentModelImport(buf, opts.Module)
		// 注释行与裸行都缺席（手写形态删过 import）兜底追加——Up 体引用
		// model 包不落空
		modelImp := "server-api/modules/" + opts.Module + "/internal/model"
		if !hasImportLine(buf, modelImp) {
			var impErr error
			if buf, impErr = appendImport(buf, modelImp); impErr != nil {
				return nil, fmt.Errorf("补 model import 失败（%s 缺少 import 块）: %w", migratePath, impErr)
			}
		}
	}
	formatted, ferr := importfmt.Process(migratePath, []byte(buf))
	if ferr != nil {
		return nil, fmt.Errorf("migrate.go 改写后语法非法（拒绝落盘）: %w", ferr)
	}
	if err := os.WriteFile(migratePath, formatted, 0o644); err != nil {
		return nil, fmt.Errorf("写 %s 失败: %w", migratePath, err)
	}
	rel := migratePath
	if r, relErr := filepath.Rel(projectRoot, migratePath); relErr == nil {
		rel = r
	}
	return &AddMigrationResult{
		Name:           name,
		Seq:            seq,
		UpFunc:         upFn,
		MigratePath:    rel,
		BaselineNotice: opts.Model != "" && !hasTableEntry(string(formatted), opts.Model),
	}, nil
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

// nextMigrationSeq 模块内下一个迁移序号：既有登记（引号内 `NNNN_<模块>_`，
// 登记项 `Name: "..."` 与手写登记名形态均算）最大序号 +1，无则 1（序号按
// 模块各起）。
func nextMigrationSeq(moduleDir, module string) (int, error) {
	re := regexp.MustCompile(`"(\d{4})_` + regexp.QuoteMeta(module) + `_`)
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
// 路径（报错点名用，缺省形态即 modules/...）。单文件读取失败 fail-loud
// （err 非nil 返回）——漏扫即漏判重名，不得静默跳过。
func findGlobalName(modulesDir, name string) (file string, ok bool, err error) {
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
			return readErr // 读失败即中止扫描——漏文件等于漏判全局重名
		}
		if re.Match(data) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if walkErr != nil {
		return "", false, walkErr
	}
	if found == "" {
		return "", false, nil
	}
	if rel, relErr := filepath.Rel(filepath.Dir(modulesDir), found); relErr == nil {
		return rel, true, nil
	}
	return found, true, nil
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

// baselineRegisterLine 基线闭包登记行（首条双轨改造锚：具名切片循环块插在其
// 后）。仅首条转换路径要求在位——纯具名形态（如 audit，无基线闭包）不经此路、
// 只须 NOTE 追加锚。
const baselineRegisterLine = "registry.RegisterMigration(migrate)"

// migrationEntryBlock 具名迁移登记项（gofmt 对齐后的逐字形态；DBConnect 取
// 模块 dao 的连接名——迁移连接与基线同源）。checksum 经 strconv.Quote 进
// 字面量——值里的引号/反斜杠不破形。
func migrationEntryBlock(name, upFunc, checksum string) string {
	return "\t\t{\n" +
		"\t\t\tName:      \"" + name + "\",\n" +
		"\t\t\tUp:        " + upFunc + ",\n" +
		"\t\t\tDBConnect: dao.DBName,\n" +
		"\t\t\tChecksum:  " + strconv.Quote(checksum) + ",\n" +
		"\t\t},\n"
}

// versionedLoopBlock 具名切片循环块：登记项 entry + NOTE 追加锚（新迁移一律
// 锚前登记，新表/索引追加新编号、不回填既有迁移）；登记错误（仅重名可能）
// 不中断装配，告警点名迁移名后继续。
func versionedLoopBlock(module, entry string) string {
	return "\tfor _, m := range []registry.Migration{\n" +
		entry +
		"\t\t" + versionedNoteAnchor + "\n" +
		"\t} {\n" +
		"\t\tif err := registry.RegisterMigrationVersioned(m); err != nil {\n" +
		"\t\t\tslog.Warn(\"" + module + " migration registration failed\", \"migration\", m.Name, \"err\", err)\n" +
		"\t\t}\n" +
		"\t}"
}

// convertToTwoTrack 基线单轨 → 双轨：基线闭包登记行保留，其后插入具名切片
// 循环块（块前空一行、块后紧贴函数收尾，gofmt 稳定）。锚行缺失由调用方先守卫。
func convertToTwoTrack(src, module, entry string) string {
	lines := strings.Split(src, "\n")
	idx := anchor.LineIndex(lines, baselineRegisterLine)
	return insertAfterLine(src, idx, versionedLoopBlock(module, entry))
}

// upFuncSkeleton Up 函数体（文件尾追加，前置一空行由调用方拼）：幂等纪律注释
// 一致；model 为空生成跳过哨兵骨架（return database.ErrMigrationSkipped——补齐
// 业务前不记账、每次启动重新参与，补齐后删除哨兵行），--model 提供时生成
// AutoMigrateWithComment 建表体（范本 modules/audit/migrate.go 形态，comment
// 缺省取模型名，经 strconv.Quote 进字面量）。
func upFuncSkeleton(module, upFunc, desc string, seq int, model, comment string) string {
	head := "// " + upFunc + " " + fmt.Sprintf("%04d", seq) + " " + desc + "。Up 须幂等（MySQL DDL 隐式提交，\n" +
		"// 至少一次语义）；执行取决于启动态时返回 database.ErrMigrationSkipped 跳过。\n"
	if model == "" {
		return head +
			"func " + upFunc + "(_ context.Context, db *gorm.DB) error {\n" +
			"\t// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）；\n" +
			"\t// 补齐业务后删除下一行的跳过哨兵——哨兵使本条不记账、每次启动重新参与\n" +
			"\treturn database.ErrMigrationSkipped\n" +
			"}"
	}
	if comment == "" {
		comment = model
	}
	return head +
		"func " + upFunc + "(_ context.Context, db *gorm.DB) error {\n" +
		"\tif err := database.AutoMigrateWithComment(db, &model." + model + "{}, " + strconv.Quote(comment) + "); err != nil {\n" +
		"\t\treturn fmt.Errorf(\"" + module + " migrate %T failed: %w\", &model." + model + "{}, err)\n" +
		"\t}\n" +
		"\treturn nil\n" +
		"}"
}

// insertAfterLine 在 src 第 idx 行（0 基）之后插入 block：块前空一行（与锚行
// 分隔）、块后不留空行（紧贴后续行）。行号由调用方给出（anchor.LineIndex 命中）。
func insertAfterLine(src string, idx int, block string) string {
	lines := strings.Split(src, "\n")
	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines)+1)
	out = append(out, lines[:idx+1]...)
	out = append(out, "")
	out = append(out, blockLines...)
	out = append(out, lines[idx+1:]...)
	return strings.Join(out, "\n")
}

// insertBeforeLine 在 src 第 idx 行（0 基）之前插入 block：块与既有行直接相邻
// （无块尾空行——登记项紧贴 NOTE 锚、import 行紧贴 model 注释行）。行号由
// 调用方给出。
func insertBeforeLine(src string, idx int, block string) string {
	lines := strings.Split(src, "\n")
	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines))
	out = append(out, lines[:idx]...)
	out = append(out, blockLines...)
	out = append(out, lines[idx:]...)
	return strings.Join(out, "\n")
}

// versionedNoteAnchor 具名迁移追加锚行（切片循环块内 NOTE 行；第二条起登记项
// 一律插该锚前，anchor.LineIndex 前缀匹配兼容行尾括注）。
const versionedNoteAnchor = "// NOTE: 新迁移在此登记（新表/索引一律追加新编号，不回填既有迁移）"

// uncommentModelImport 解开 model import 注释行（与 internal/genrepo 的
// uncommentModelImport 同语义实现，两处保持同步）：注释行
// // "server-api/modules/<m>/internal/model" … 整行替换为裸 import 行（行尾
// 注释一并去掉）；裸行已存在（非注释）原样返回。
func uncommentModelImport(src, module string) string {
	modelPath := "server-api/modules/" + module + "/internal/model"
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") && strings.Contains(line, "\""+modelPath+"\"") {
			lines[i] = "\t" + "\"" + modelPath + "\""
			break
		}
	}
	return strings.Join(lines, "\n")
}

// hasTableEntry 基线 tables map 已登记该模型（非注释行含 `&model.<Struct>{}:`）；
// --model 提供时据此置位 BaselineNotice（登记归 gen-repo，本命令不动基线 map）。
func hasTableEntry(src, structName string) bool {
	mark := "&model." + structName + "{}:"
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(line, mark) {
			return true
		}
	}
	return false
}

// addImportsBeforeModelComment 把 imports 逐行插在 model import 注释行之前
// （new-module 产物形态：注释行含 modules/<模块>/internal/model"）。插在注释行
// 之前是关键几何——goimports 把独立注释行归为其后首个条目的 doc，插在注释行
// 之后会把注释拖进 std 段；插在之前则归段后注释行仍留本项目段、夹在 registry
// 与 dao 之间。注释行缺席（已解开 import 或手写形态）回退逐行 appendImport，
// importfmt 归段兜底；已在的 import 行级跳过（幂等）。
func addImportsBeforeModelComment(src, module string, imports []string) string {
	pending := make([]string, 0, len(imports))
	for _, imp := range imports {
		if hasImportLine(src, imp) {
			continue
		}
		pending = append(pending, imp)
	}
	if len(pending) == 0 {
		return src
	}
	modelMark := "modules/" + module + "/internal/model\""
	idx := -1
	for i, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") && strings.Contains(trimmed, modelMark) {
			idx = i
			break
		}
	}
	if idx < 0 {
		out := src
		for _, imp := range pending {
			var err error
			if out, err = appendImport(out, imp); err != nil {
				return out // import 块缺失不可达（migrate.go 已守卫为 new-module 产物），保持原样
			}
		}
		return out
	}
	blockLines := make([]string, 0, len(pending))
	for _, imp := range pending {
		blockLines = append(blockLines, "\t\""+imp+"\"")
	}
	return insertBeforeLine(src, idx, strings.Join(blockLines, "\n"))
}
