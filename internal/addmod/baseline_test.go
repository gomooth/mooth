package addmod

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// TestBaselineFileSuffix 契约名钉测：结构化元数据带格式后缀（家族命名规则）。
func TestBaselineFileSuffix(t *testing.T) {
	if BaselineFile != ".mooth-install.toml" {
		t.Fatalf("BaselineFile = %q, want .mooth-install.toml", BaselineFile)
	}
}

// TestBaselineRoundtrip 往返：TOML 落盘 → LoadBaseline 全字段一致
// （含快照格式版本与枚举/错误码/路由三类扩展快照）。
func TestBaselineRoundtrip(t *testing.T) {
	root := t.TempDir()
	want := &Baseline{
		Version:     "0.2.0",
		Ref:         "rbac/v0.2.0",
		Source:      "https://example.com/modules",
		InstalledAt: "2026-12-03T01:00:00+08:00",
		Files:       map[string]string{"module.go": "abc123", "internal/model/thing.go": "def456"},
		Format:      BaselineSnapshotFormat,
		Models: ModelSnapshot{
			"Thing": {{Name: "ID", Type: "int64", Tag: ""}},
		},
		Enums:  map[string][]string{"Color": {"Red", "Green"}},
		Codes:  map[string]string{"CodeA": "101001"},
		Routes: []string{"/a", "/b"},
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(want); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, BaselineFile), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBaseline(root)
	if err != nil {
		t.Fatalf("LoadBaseline: %v", err)
	}
	if got.Version != want.Version || got.Source != want.Source || got.InstalledAt != want.InstalledAt {
		t.Fatalf("标量字段不一致: %+v vs %+v", got, want)
	}
	if got.Files["module.go"] != "abc123" || got.Files["internal/model/thing.go"] != "def456" {
		t.Fatalf("Files 不一致: %v", got.Files)
	}
	if got.Format != BaselineSnapshotFormat {
		t.Fatalf("Format = %d, want %d", got.Format, BaselineSnapshotFormat)
	}
	if len(got.Models["Thing"]) != 1 || got.Models["Thing"][0].Name != "ID" {
		t.Fatalf("Models 不一致: %v", got.Models)
	}
	if len(got.Enums["Color"]) != 2 || got.Enums["Color"][1] != "Green" {
		t.Fatalf("Enums 不一致: %v", got.Enums)
	}
	if got.Codes["CodeA"] != "101001" {
		t.Fatalf("Codes 不一致: %v", got.Codes)
	}
	if len(got.Routes) != 2 || got.Routes[1] != "/b" {
		t.Fatalf("Routes 不一致: %v", got.Routes)
	}
}

// TestLoadBaselineLegacyFlattens 旧格式基线（模型按文件路径嵌套存放、无
// format 键）：读取时按结构体名摊平、Format 视为 1，其余字段保真。
func TestLoadBaselineLegacyFlattens(t *testing.T) {
	root := t.TempDir()
	content := `
version = "v1.0.0"
source = "https://example.com/modules"
installed_at = "2026-12-03T01:00:00+08:00"

[files]
"module.go" = "abc123"

[[models."internal/model/thing.go".Thing]]
Name = "ID"
Type = "int64"
Tag = ""

[[models."internal/model/thing.go".Thing]]
Name = "Name"
Type = "string"
Tag = ""

[[models."internal/model/extra.go".Extra]]
Name = "ID"
Type = "int64"
Tag = ""
`
	if err := os.WriteFile(filepath.Join(root, BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBaseline(root)
	if err != nil {
		t.Fatalf("旧格式基线应可读: %v", err)
	}
	if got.Format != 1 {
		t.Fatalf("旧格式 Format 应视为 1, 实得 %d", got.Format)
	}
	if got.Version != "v1.0.0" || got.Files["module.go"] != "abc123" {
		t.Fatalf("标量与 Files 应保真: %+v", got)
	}
	if len(got.Models["Thing"]) != 2 || got.Models["Thing"][1].Name != "Name" {
		t.Fatalf("Thing 应摊平为结构体名键（两字段）: %v", got.Models)
	}
	if len(got.Models["Extra"]) != 1 {
		t.Fatalf("Extra 应摊平（跨文件聚合）: %v", got.Models)
	}
}

// TestBaselineRejectsUnknownKeys 严格键：文件含结构体未声明的键即报错
// （防拼错静默失效——基线字段拼写错误不能静默丢弃）。
func TestBaselineRejectsUnknownKeys(t *testing.T) {
	root := t.TempDir()
	content := "version = \"v1\"\nunexpected_key = \"x\"\n"
	if err := os.WriteFile(filepath.Join(root, BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBaseline(root)
	if err == nil {
		t.Fatal("未知键应报错")
	}
	if !strings.Contains(err.Error(), "未知键") {
		t.Fatalf("错误应指明未知键: %v", err)
	}
}

// TestInstallWritesToml Install 落盘介质断言：基线文件是 TOML 形态
// （键值行而非 JSON 对象）。
func TestInstallWritesToml(t *testing.T) {
	target, source := buildFixture(t)
	if err := Install(Options{
		Name:       "rbac",
		Resolved:   &Resolved{Dir: source, Ref: "rbac/v9.9.9", Version: "9.9.9", Source: source},
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage/config/config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(target, "modules", "rbac", BaselineFile))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "version = \"9.9.9\"") {
		t.Fatalf("基线应为 TOML 键值形态, 实得:\n%s", text)
	}
	if strings.Contains(text, "{") {
		t.Fatalf("不应为 JSON 形态:\n%s", text)
	}
}

// TestLoadBaselineMissing 无基线文件：nil 零错误（存量安装形态）。
func TestLoadBaselineMissing(t *testing.T) {
	got, err := LoadBaseline(t.TempDir())
	if err != nil {
		t.Fatalf("无文件应零错误: %v", err)
	}
	if got != nil {
		t.Fatalf("无文件应返回 nil, 实得 %+v", got)
	}
}

// TestLoadBaselineCorrupt 坏 TOML：报错含「基线文件损坏」并指路重装。
func TestLoadBaselineCorrupt(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, BaselineFile), []byte("= not toml"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBaseline(root)
	if err == nil {
		t.Fatal("坏 TOML 应报错")
	}
	if !strings.Contains(err.Error(), "基线文件损坏") {
		t.Fatalf("错误应含基线文件损坏指引: %v", err)
	}
}

// TestTreeHashes 逐文件哈希：根下 .mooth-install.toml 跳过、嵌套键为斜杠相对路径。
func TestTreeHashes(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"module.go":                 "package rbac\n",
		"internal/model/thing.go":   "package model\n",
		BaselineFile:                "version = \"x\"\n",
		"nested/.mooth-module.toml": "name = \"rbac\"\n", // 非根下同名文件不跳过
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := TreeHashes(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("恰 3 键（根下 .mooth-install.toml 跳过）, 实得 %d: %v", len(got), got)
	}
	if _, ok := got["module.go"]; !ok {
		t.Fatal("缺 module.go 键")
	}
	if _, ok := got["internal/model/thing.go"]; !ok {
		t.Fatal("缺嵌套斜杠键 internal/model/thing.go")
	}
	if _, ok := got["nested/.mooth-module.toml"]; !ok {
		t.Fatal("嵌套同名文件不应被跳过")
	}
}

// TestInstallUsesResolved 升级链直通形态：基线三字段逐一取自 Resolved。
func TestInstallUsesResolved(t *testing.T) {
	target, source := buildFixture(t)
	if err := Install(Options{
		Name:       "rbac",
		Resolved:   &Resolved{Dir: source, Ref: "rbac/v9.9.9", Version: "9.9.9", Source: "https://example.com/m"},
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage/config/config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	if b.Version != "9.9.9" || b.Ref != "rbac/v9.9.9" || b.Source != "https://example.com/m" {
		t.Fatalf("基线三字段应逐一取自 Resolved: %+v", b)
	}
	if b.Format != BaselineSnapshotFormat || BaselineSnapshotFormat != 3 {
		t.Fatalf("Format = %d, want %d（快照格式 3）", b.Format, BaselineSnapshotFormat)
	}
	if b.InstalledAt == "" {
		t.Fatal("InstalledAt 应非空")
	}
}

// TestInstallRemoteStampsRemoteSource 关键回归：远端取版（本地 git 仓作
// 远端）装出，基线 Source 记传入的 Remote 原值，不得含缓存目录路径。
func TestInstallRemoteStampsRemoteSource(t *testing.T) {
	target, source := buildFixture(t)
	gitInit(t, source)
	gitTag := func(tag string) {
		t.Helper()
		cmd := exec.Command("git", "-C", source, "tag", tag)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git tag 失败: %v\n%s", err, out)
		}
	}
	gitTag("rbac/v0.1.0")
	cache := filepath.Join(t.TempDir(), "market")
	if err := Install(Options{
		Name: "rbac", Remote: source, Version: "0.1.0", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage/config/config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	if b.Source != source {
		t.Fatalf("Source = %q, want 传入的 Remote 原值 %q", b.Source, source)
	}
	if strings.Contains(b.Source, cache) {
		t.Fatalf("Source 不得含缓存目录路径: %q", b.Source)
	}
	if b.Version != "0.1.0" || b.Ref != "rbac/v0.1.0" {
		t.Fatalf("Version/Ref 应取自模块 tag: %+v", b)
	}
}

// TestInstallStampsBaselineGitSha 本地 git clone 源（缺省取当前内容）：
// Ref=HEAD sha、Version=声明版本（夹具声明无 version 时为空串）、Source=路径。
func TestInstallStampsBaselineGitSha(t *testing.T) {
	target, source := buildFixture(t)
	gitInit(t, source)
	head := gitHead(t, source)
	if err := Install(Options{
		Name: "rbac", Source: source,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage/config/config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	if b.Ref != head {
		t.Fatalf("Ref = %q, want HEAD sha %q", b.Ref, head)
	}
	if b.Version != "" {
		t.Fatalf("Version = %q, want 声明版本（夹具无声明为空串）", b.Version)
	}
	if b.Source != source {
		t.Fatalf("Source = %q, want 本地路径 %q", b.Source, source)
	}
}

// TestInstallStampsBaselineLocalFallback 非 git 目录源：local:<路径> 形态
// （无升级基线形态）；Files 覆盖模块树、Models 捕获 model 文件。
func TestInstallStampsBaselineLocalFallback(t *testing.T) {
	target, source := buildFixture(t)
	modelDir := filepath.Join(source, "modules", "rbac", "internal", "model")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "thing.go"), []byte("package model\n\ntype Thing struct {\n\tID int64\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(Options{
		Name: "rbac", Source: source,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage/config/config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	if b.Version != "local:"+source {
		t.Fatalf("Version = %q, want local:%s", b.Version, source)
	}
	for _, key := range []string{"module.go", "README.md", "langs/zh-CN.json", "internal/model/thing.go"} {
		if _, ok := b.Files[key]; !ok {
			t.Errorf("Files 缺 %q: %v", key, b.Files)
		}
	}
	if _, ok := b.Files[BaselineFile]; ok {
		t.Error("Files 不应含基线自身")
	}
	if b.Format != BaselineSnapshotFormat {
		t.Errorf("装时基线 Format = %d, want %d", b.Format, BaselineSnapshotFormat)
	}
	if len(b.Models["Thing"]) != 1 {
		t.Fatalf("Models 应以结构体名捕获 Thing: %v", b.Models)
	}
}

// gitInit 临时仓初始化（测试夹具）。
func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v\n%s", args, err, out)
		}
	}
}

// gitHead 取 HEAD sha（测试期望值）。
func gitHead(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("rev-parse 失败: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestLoadBaselineMissingFormatKeyIsLegacy 有 version/files 等基线键、但没写
// format 键（旧版 mooth 写出的形态，且模型快照为空不触发旧结构回退）：
// Format 按 1 读（旧格式语义），不得得 0。
func TestLoadBaselineMissingFormatKeyIsLegacy(t *testing.T) {
	root := t.TempDir()
	content := "version = \"v1.0.0\"\nsource = \"https://example.com/modules\"\ninstalled_at = \"2026-12-03T01:00:00Z\"\n\n[files]\n\"module.go\" = \"abc\"\n"
	if err := os.WriteFile(filepath.Join(root, BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := LoadBaseline(root)
	if err != nil {
		t.Fatalf("旧格式键形态应能读入: %v", err)
	}
	if b.Format != 1 {
		t.Errorf("format 键未写应按旧格式 1 读，实际 %d", b.Format)
	}
}

// TestBaselineRoundtripRef 往返：Ref 字段写入读回一致，Format 记快照格式 3。
func TestBaselineRoundtripRef(t *testing.T) {
	root := t.TempDir()
	want := &Baseline{
		Version: "0.1.0",
		Ref:     "rbac/v0.2.0",
		Source:  "https://example.com/modules",
		Format:  BaselineSnapshotFormat,
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(want); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, BaselineFile), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBaseline(root)
	if err != nil {
		t.Fatalf("LoadBaseline: %v", err)
	}
	if got.Ref != "rbac/v0.2.0" {
		t.Fatalf("Ref = %q, want rbac/v0.2.0", got.Ref)
	}
	if got.Format != BaselineSnapshotFormat || BaselineSnapshotFormat != 3 {
		t.Fatalf("Format = %d, want %d（快照格式 3）", got.Format, BaselineSnapshotFormat)
	}
}

// TestRefOrVersionFallsBack Ref 空时取版回退到 Version（旧基线无 ref 键形态）。
func TestRefOrVersionFallsBack(t *testing.T) {
	b := &Baseline{Version: "v1.2.3"}
	if got := b.RefOrVersion(); got != "v1.2.3" {
		t.Fatalf("RefOrVersion = %q, want v1.2.3", got)
	}
	b.Ref = "rbac/v0.2.0"
	if got := b.RefOrVersion(); got != "rbac/v0.2.0" {
		t.Fatalf("RefOrVersion = %q, want rbac/v0.2.0", got)
	}
}

// TestLoadLegacyFormatsKeepRefEmpty 既有两个旧格式夹具各读一次：Ref 应为空
// （旧格式无 ref 键，回退语义由 RefOrVersion 承担）。
func TestLoadLegacyFormatsKeepRefEmpty(t *testing.T) {
	// 夹具一：模型按文件路径嵌套的旧结构（触发旧结构回退）
	root1 := t.TempDir()
	content1 := "version = \"v1.0.0\"\n\n[files]\n\"module.go\" = \"abc\"\n\n[[models.\"internal/model/thing.go\".Thing]]\nName = \"ID\"\nType = \"int64\"\nTag = \"\"\n"
	if err := os.WriteFile(filepath.Join(root1, BaselineFile), []byte(content1), 0o644); err != nil {
		t.Fatal(err)
	}
	// 夹具二：有基线键但没写 format 键（旧版 mooth 写出形态）
	root2 := t.TempDir()
	content2 := "version = \"v1.0.0\"\nsource = \"https://example.com/modules\"\ninstalled_at = \"2026-12-03T01:00:00Z\"\n\n[files]\n\"module.go\" = \"abc\"\n"
	if err := os.WriteFile(filepath.Join(root2, BaselineFile), []byte(content2), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, root := range []string{root1, root2} {
		b, err := LoadBaseline(root)
		if err != nil {
			t.Fatalf("夹具 %d 旧格式应可读: %v", i+1, err)
		}
		if b.Ref != "" {
			t.Errorf("夹具 %d 旧格式 Ref 应为空, 实得 %q", i+1, b.Ref)
		}
	}
}

// TestNormalizeSource 来源归一：缓存路径还原远端地址（origin 优先、指纹
// 兜底、对不上为空）；普通本地路径与 URL 原样。
func TestNormalizeSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cache, err := cacheRoot("")
	if err != nil {
		t.Fatal(err)
	}

	// 形态一：克隆目录在、origin=某地址 → 返回 origin
	origin := "https://example.com/org/modules.git"
	cloneDir := filepath.Join(cache, remoteKeyOf("https://other.example.com/m"), "0.2.0")
	if err := os.MkdirAll(cloneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", cloneDir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init 失败: %v\n%s", err, out)
	}
	if out, err := exec.Command("git", "-C", cloneDir, "remote", "add", "origin", origin).CombinedOutput(); err != nil {
		t.Fatalf("git remote add 失败: %v\n%s", err, out)
	}
	if got := NormalizeSource(cloneDir); got != origin {
		t.Fatalf("缓存路径应归一为 origin: got %q, want %q", got, origin)
	}

	// 形态二：克隆目录已删、父目录名 == remoteKeyOf(DefaultRemote) → DefaultRemote
	ghostDir := filepath.Join(cache, remoteKeyOf(DefaultRemote), "0.1.0")
	if got := NormalizeSource(ghostDir); got != DefaultRemote {
		t.Fatalf("指纹匹配应归一为 DefaultRemote: got %q, want %q", got, DefaultRemote)
	}

	// 形态三：指纹对不上 → 空串
	if got := NormalizeSource(filepath.Join(cache, "deadbeef", "0.1.0")); got != "" {
		t.Fatalf("指纹不匹配应得空串: got %q", got)
	}

	// 形态四：普通本地路径、URL → 原样返回
	for _, src := range []string{"/tmp/somewhere/modules", "https://github.com/gomooth/modules"} {
		if got := NormalizeSource(src); got != src {
			t.Fatalf("非缓存路径应原样返回: got %q, want %q", got, src)
		}
	}
}

// TestIsLocalBaseline local: 前缀判定（与既有 local:<路径> 形态口径一致）。
func TestIsLocalBaseline(t *testing.T) {
	if !IsLocalBaseline(&Baseline{Version: "local:/tmp/src"}) {
		t.Fatal("local: 前缀应判 true")
	}
	if IsLocalBaseline(&Baseline{Version: "v1.0.0"}) {
		t.Fatal("tag 形态应判 false")
	}
}

// TestLoadBaselineNewerFormatRefuses 基线快照格式高于本 mooth 支持（更新版
// mooth 写出的基线）：明确报错指路升级 mooth（向前兼容——旧工具读不懂新
// 格式不能静默按旧格式误解）。
func TestLoadBaselineNewerFormatRefuses(t *testing.T) {
	root := t.TempDir()
	content := "version = \"v9.0.0\"\nsource = \"https://example.com/modules\"\ninstalled_at = \"2026-12-03T01:00:00Z\"\nformat = 99\n\n[files]\n\"module.go\" = \"abc\"\n"
	if err := os.WriteFile(filepath.Join(root, BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := LoadBaseline(root)
	if err == nil || !strings.Contains(err.Error(), "请升级 mooth") {
		t.Fatalf("快照格式超前应报错并指路升级 mooth，实得: %v", err)
	}
}
