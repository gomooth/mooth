package engineenable

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// TestOwnersAddRelease 归属登记与释放：登记按引擎追加模块并去重；释放一个
// 模块返回剩余数；列表清空则该引擎移出归属表，整表清空则归属文件删除。
// 没有归属文件（存量项目）读出空表且不报错。
func TestOwnersAddRelease(t *testing.T) {
	dir := t.TempDir()

	owners, err := LoadOwners(dir)
	if err != nil {
		t.Fatalf("没有归属文件应读出空表, got err %v", err)
	}
	if len(owners) != 0 {
		t.Fatalf("没有归属文件应读出空表, got %v", owners)
	}

	for _, module := range []string{"order", "pay", "order"} {
		if err := AddOwner(dir, "kafka", module); err != nil {
			t.Fatalf("登记 %s 失败: %v", module, err)
		}
	}
	if err := AddOwner(dir, "httpsqs", "order"); err != nil {
		t.Fatalf("登记 httpsqs 失败: %v", err)
	}
	owners, err = LoadOwners(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Owners{"kafka": {"order", "pay"}, "httpsqs": {"order"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("登记后归属表 = %v, 期望 %v（重复登记应去重）", owners, want)
	}

	// 文件可读：首部说明注释 + 引擎表 + modules 键
	data, err := os.ReadFile(filepath.Join(dir, OwnersFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# 引擎接线归属（mooth 独占维护）", "[kafka]", `modules = ["order", "pay"]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("归属文件应含 %q:\n%s", want, data)
		}
	}

	remaining, err := ReleaseOwner(dir, "kafka", "order")
	if err != nil || remaining != 1 {
		t.Fatalf("释放 order 后剩余应为 1, got %d err %v", remaining, err)
	}
	// 释放未登记的模块：表不变，剩余数如实
	remaining, err = ReleaseOwner(dir, "kafka", "ghost")
	if err != nil || remaining != 1 {
		t.Fatalf("释放未登记模块剩余应为 1, got %d err %v", remaining, err)
	}
	remaining, err = ReleaseOwner(dir, "kafka", "pay")
	if err != nil || remaining != 0 {
		t.Fatalf("释放最后一个模块后剩余应为 0, got %d err %v", remaining, err)
	}
	owners, err = LoadOwners(dir)
	if err != nil {
		t.Fatal(err)
	}
	want = Owners{"httpsqs": {"order"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("归属清空的引擎应移出归属表, got %v, 期望 %v", owners, want)
	}

	remaining, err = ReleaseOwner(dir, "httpsqs", "order")
	if err != nil || remaining != 0 {
		t.Fatalf("释放最后一个模块后剩余应为 0, got %d err %v", remaining, err)
	}
	if _, err := os.Stat(filepath.Join(dir, OwnersFile)); !os.IsNotExist(err) {
		t.Fatalf("归属表清空后归属文件应删除, stat err=%v", err)
	}
	owners, err = LoadOwners(dir)
	if err != nil || len(owners) != 0 {
		t.Fatalf("归属文件删除后应读出空表, got %v err %v", owners, err)
	}
}

// TestOwnersRejectsInvalidArgs 登记与释放的参数防线：缺省引擎 redis、未知
// 引擎、空模块名都不登记（登记了会让归属文件读不回来），且不落文件。
func TestOwnersRejectsInvalidArgs(t *testing.T) {
	dir := t.TempDir()
	cases := []struct{ name, engine, module string }{
		{"缺省引擎不登记", "redis", "order"},
		{"未知引擎", "nats", "order"},
		{"空模块名", "kafka", ""},
	}
	for _, c := range cases {
		if err := AddOwner(dir, c.engine, c.module); err == nil {
			t.Errorf("%s: AddOwner 应报错", c.name)
		}
		if _, err := ReleaseOwner(dir, c.engine, c.module); err == nil {
			t.Errorf("%s: ReleaseOwner 应报错", c.name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, OwnersFile)); !os.IsNotExist(err) {
		t.Errorf("非法参数不得落归属文件, stat err=%v", err)
	}
}

// TestOwnersStrictUnknownKey 归属文件严格解析：未知键、非法 TOML、未登记过
// 的引擎名一律报错；报错时读、登记、释放都不改写文件（调用方据此在改动
// 任何接线之前停下）。
func TestOwnersStrictUnknownKey(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"未知键", "[kafka]\ntopics = []\n", "未知键 kafka.topics"},
		{"非法 TOML", "[kafka\nmodules = []\n", "不是合法 TOML"},
		{"未知引擎", "[nats]\nmodules = [\"order\"]\n", `未知引擎 "nats"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, OwnersFile)
			writeFixtureFile(t, path, c.src)
			if _, err := LoadOwners(dir); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadOwners 应报含 %q 的错误, got %v", c.want, err)
			}
			if err := AddOwner(dir, "kafka", "order"); err == nil {
				t.Error("归属文件损坏时 AddOwner 应报错")
			}
			if _, err := ReleaseOwner(dir, "kafka", "order"); err == nil {
				t.Error("归属文件损坏时 ReleaseOwner 应报错")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.src {
				t.Errorf("归属文件损坏时不得改写文件, got:\n%s", got)
			}
		})
	}
}

// TestLoadOwnersMatrix 归属文件双读矩阵：仅新落点（.mooth/engines.toml）与
// 仅旧落点（仓根 .mooth-engines.toml）都读出归属表；新旧并存以新落点为准
// （旧落点的差异登记忽略）；两者都无读出空表且不报错——从来没有归属文件的
// 存量项目缺省语义不变。
func TestLoadOwnersMatrix(t *testing.T) {
	newSrc := "[kafka]\nmodules = [\"order\"]\n"
	legacySrc := "[httpsqs]\nmodules = [\"order\"]\n"
	cases := []struct {
		name              string
		newSrc, legacySrc string
		want              Owners
	}{
		{"仅新落点", newSrc, "", Owners{"kafka": {"order"}}},
		{"仅旧落点", "", legacySrc, Owners{"httpsqs": {"order"}}},
		{"新旧并存取新", newSrc, legacySrc, Owners{"kafka": {"order"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.newSrc != "" {
				writeFixtureFile(t, filepath.Join(dir, moothpaths.EnginesFile), c.newSrc)
			}
			if c.legacySrc != "" {
				writeFixtureFile(t, filepath.Join(dir, moothpaths.LegacyEnginesFile), c.legacySrc)
			}
			owners, err := LoadOwners(dir)
			if err != nil {
				t.Fatalf("LoadOwners 不应报错: %v", err)
			}
			if !reflect.DeepEqual(owners, c.want) {
				t.Fatalf("归属表 = %v, 期望 %v", owners, c.want)
			}
		})
	}

	// 均无：空表且不报错（存量项目从来没有归属文件的缺省语义）
	dir := t.TempDir()
	owners, err := LoadOwners(dir)
	if err != nil || len(owners) != 0 {
		t.Fatalf("均无归属文件应读出空表且不报错, got %v err %v", owners, err)
	}
}

// TestMigrateLegacyOwners 旧落点迁移：仅旧落点时整文件搬入 .mooth/engines.toml
// （内容逐字不变）且旧落点消失；新旧并存只删旧落点（以新落点为准，逐字不动）；
// 两者都无则无事——连 .mooth/ 目录都不创建。
func TestMigrateLegacyOwners(t *testing.T) {
	legacySrc := "[httpsqs]\nmodules = [\"order\"]\n"
	newSrc := "[kafka]\nmodules = [\"pay\"]\n"

	t.Run("仅旧落点搬入新落点", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, filepath.Join(dir, moothpaths.LegacyEnginesFile), legacySrc)
		if err := MigrateLegacyOwners(dir); err != nil {
			t.Fatalf("迁移失败: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(dir, moothpaths.EnginesFile))
		if err != nil {
			t.Fatalf("迁移后新落点应存在: %v", err)
		}
		if string(got) != legacySrc {
			t.Errorf("迁移应逐字搬入, got:\n%s", got)
		}
		if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyEnginesFile)); !os.IsNotExist(err) {
			t.Errorf("迁移后旧落点应消失, stat err=%v", err)
		}
	})

	t.Run("新旧并存只删旧", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, filepath.Join(dir, moothpaths.EnginesFile), newSrc)
		writeFixtureFile(t, filepath.Join(dir, moothpaths.LegacyEnginesFile), legacySrc)
		if err := MigrateLegacyOwners(dir); err != nil {
			t.Fatalf("迁移失败: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(dir, moothpaths.EnginesFile))
		if err != nil || string(got) != newSrc {
			t.Errorf("新落点应逐字保留, got %q err %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyEnginesFile)); !os.IsNotExist(err) {
			t.Errorf("旧落点应删除, stat err=%v", err)
		}
	})

	t.Run("均无则无事", func(t *testing.T) {
		dir := t.TempDir()
		if err := MigrateLegacyOwners(dir); err != nil {
			t.Fatalf("无旧文件不应报错: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, moothpaths.Dir)); !os.IsNotExist(err) {
			t.Errorf("均无时不得创建 %s 目录, stat err=%v", moothpaths.Dir, err)
		}
	})
}

// TestAddOwnerRemovesLegacy 补登记写者路径的旧落点收编：旧布局仓（仓根
// .mooth-engines.toml 已有一条登记）上补登记另一模块，成功后新落点同时含
// 既有登记与新登记，旧落点消失——「已接线只补登记」的成功路径不得留下
// 新旧两份内容不一致的归属文件。
func TestAddOwnerRemovesLegacy(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFile(t, filepath.Join(dir, moothpaths.LegacyEnginesFile), "[kafka]\nmodules = [\"m1\"]\n")

	if err := AddOwner(dir, "kafka", "m2"); err != nil {
		t.Fatalf("补登记失败: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, moothpaths.EnginesFile))
	if err != nil {
		t.Fatalf("补登记后新落点应存在: %v", err)
	}
	owners, err := LoadOwners(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Owners{"kafka": {"m1", "m2"}}
	if !reflect.DeepEqual(owners, want) {
		t.Errorf("新落点应同时含既有登记与新登记, got %v, 期望 %v", owners, want)
	}
	for _, m := range []string{"m1", "m2"} {
		if !strings.Contains(string(got), m) {
			t.Errorf("新落点应含登记 %s:\n%s", m, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyEnginesFile)); !os.IsNotExist(err) {
		t.Errorf("补登记成功后旧落点应消失, stat err=%v", err)
	}
}

// TestOwnersEnginesOf 模块登记了哪些引擎：按引擎名升序；未登记返回 nil。
func TestOwnersEnginesOf(t *testing.T) {
	owners := Owners{"kafka": {"order", "pay"}, "httpsqs": {"order"}, "rabbitmq": {"pay"}}
	if got, want := owners.EnginesOf("order"), []string{"httpsqs", "kafka"}; !reflect.DeepEqual(got, want) {
		t.Errorf("EnginesOf(order) = %v, 期望 %v", got, want)
	}
	if got := owners.EnginesOf("ghost"); got != nil {
		t.Errorf("未登记模块应返回 nil, got %v", got)
	}
}

// TestWiredEngines 仓内已接线的可连带启用引擎（按名升序）；engines.go 不在
// （非模板仓根）返回空且不报错；redis 为模板自带，不在返回值内。
func TestWiredEngines(t *testing.T) {
	dir := t.TempDir()
	wired, err := WiredEngines(dir)
	if err != nil || len(wired) != 0 {
		t.Fatalf("engines.go 不在时应返回空, got %v err %v", wired, err)
	}

	src := enginesV2Fixture
	for _, engine := range []string{"rabbitmq", "kafka"} {
		src, err = InsertEngineBlocks("engines.go", src, engine)
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, EnginesRelPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	wired, err = WiredEngines(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"kafka", "rabbitmq"}; !reflect.DeepEqual(wired, want) {
		t.Errorf("WiredEngines = %v, 期望 %v", wired, want)
	}
}

// TestMarkedBlocks 注册块的标记情况：连带启用写入的注册块都带标记，旧版模板
// 形态（手工接线）的都不带，未接线的引擎两者皆无；源文本语法非法、标记下方
// 不是该引擎的注册块时报错。
func TestMarkedBlocks(t *testing.T) {
	src, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name             string
		src, engine      string
		marked, unmarked int
	}{
		{"连带启用写入的注册块带标记", src, "kafka", 2, 0},
		{"同一文件里的其他引擎未接线", src, "rabbitmq", 0, 0},
		{"旧版模板形态的注册块不带标记", enginesNoAnchorFixture, "kafka", 0, 2},
		{"基座未接线", enginesV2Fixture, "kafka", 0, 0},
	}
	for _, c := range cases {
		marked, unmarked, err := MarkedBlocks(c.src, c.engine)
		if err != nil || marked != c.marked || unmarked != c.unmarked {
			t.Errorf("%s: MarkedBlocks = (%d, %d, %v), 期望 (%d, %d, nil)", c.name, marked, unmarked, err, c.marked, c.unmarked)
		}
	}
	if _, _, err := MarkedBlocks("package queuer\nfunc (", "kafka"); err == nil {
		t.Error("源文本语法非法应报错")
	}
	stale := strings.Replace(enginesV2Fixture, "\t// NOTE: 新消费引擎注册块加在此处之前",
		"\t// "+engineMarker("kafka")+"\n\tcustom := 1\n\t_ = custom\n\n\t// NOTE: 新消费引擎注册块加在此处之前", 1)
	if _, _, err := MarkedBlocks(stale, "kafka"); err == nil {
		t.Error("标记下方不是该引擎的注册块应报错")
	}
}

// TestEnableRecordsOwnerAndMarker 连带启用留下两样凭据：engines.go 里每个注册
// 块的上一行有标记注释，仓根归属文件登记了引入该引擎的模块。缺模块名、
// 归属文件损坏时在改动任何文件之前报错（真跑 go get，需要模块缓存或代理）。
func TestEnableRecordsOwnerAndMarker(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的启用验证")
	}
	dir := writeEnableFixture(t)
	var err error
	captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
	if err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("启用 kafka 失败: %v", err)
	}

	enginesSrc, err := os.ReadFile(filepath.Join(dir, EnginesRelPath))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(enginesSrc), "// "+engineMarker("kafka")); got != 2 {
		t.Errorf("消费与生产两个注册块上方应各有标记注释，实际 %d 处:\n%s", got, enginesSrc)
	}
	for _, block := range []string{consumeBlocks["kafka"], produceBlocks["kafka"]} {
		if !strings.Contains(string(enginesSrc), "// "+engineMarker("kafka")+"\n"+block) {
			t.Errorf("注册块上一行应是标记注释:\n%s", enginesSrc)
		}
	}
	owners, err := LoadOwners(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Owners{"kafka": {"demo"}}); !reflect.DeepEqual(owners, want) {
		t.Errorf("启用后归属表 = %v, 期望 %v", owners, want)
	}

}

// TestEnableValidatesOwnerFirst 启用前先校验归属：缺模块名、归属文件损坏时
// 报错且不改动任何文件（go get 不执行）。
func TestEnableValidatesOwnerFirst(t *testing.T) {
	dir := writeEnableFixture(t)
	goModBefore := readFixtureFile(t, filepath.Join(dir, "go.mod"))

	if err := Enable(dir, "kafka", ""); err == nil {
		t.Error("缺模块名应报错")
	}
	writeFixtureFile(t, filepath.Join(dir, OwnersFile), "[kafka]\ntopics = []\n")
	if err := Enable(dir, "kafka", "demo"); err == nil || !strings.Contains(err.Error(), "未知键") {
		t.Errorf("归属文件损坏时应报错, got %v", err)
	}
	if got := readFixtureFile(t, filepath.Join(dir, "go.mod")); got != goModBefore {
		t.Errorf("校验失败时不得改动 go.mod:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, OwnersFile)); err != nil {
		t.Errorf("校验失败时不得改动归属文件: %v", err)
	}
}

// TestDisableRemovesWiring 启用的逆操作：启用后拆除，engines.go 回到启用前
// 的原文（注册块与 import 行一并移除）、两份配置文件的引擎段删除、go.mod
// 不再依赖该驱动，报告写明拆除了什么（真跑 go get 与 go mod tidy）。
func TestDisableRemovesWiring(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的拆除验证")
	}
	dir := writeEnableFixture(t)
	// 两份配置文件都在（新克隆的模板仓缺 config.toml，本地开发时补上）
	example := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"))
	if err := os.WriteFile(filepath.Join(dir, "storage", "config", "config.toml"), []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
	if err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("启用 kafka 失败: %v", err)
	}

	var report bytes.Buffer
	if err := DisableTo(&report, dir, "kafka"); err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("拆除 kafka 失败: %v", err)
	}

	enginesSrc := readFixtureFile(t, filepath.Join(dir, EnginesRelPath))
	if enginesSrc != enginesV2Fixture {
		t.Errorf("拆除后 engines.go 应回到启用前原文:\n%s", enginesSrc)
	}
	for _, name := range []string{"config.example.toml", "config.toml"} {
		if got := readFixtureFile(t, filepath.Join(dir, "storage", "config", name)); got != example {
			t.Errorf("拆除后 %s 应回到启用前原文:\n%s", name, got)
		}
	}
	goModSrc := readFixtureFile(t, filepath.Join(dir, "go.mod"))
	if _, ok := goModRequireVersion(goModSrc, Drivers["kafka"].Pkg); ok {
		t.Errorf("拆除后 go.mod 不应再依赖 %s:\n%s", Drivers["kafka"].Pkg, goModSrc)
	}
	for _, want := range []string{"kafka", EnginesRelPath, Drivers["kafka"].Pkg, "[consumer.kafka]", "[producer.kafka]", "go mod tidy"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("拆除报告应含 %q:\n%s", want, report.String())
		}
	}
}

// TestDisableWithoutMarkerKeepsWiring 手工接线（或旧版 mooth 留下）的注册块
// 不带标记：接线一律不动，报告说明原因并列出手工拆除步骤。
func TestDisableWithoutMarkerKeepsWiring(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFile(t, filepath.Join(dir, EnginesRelPath), enginesNoAnchorFixture)
	writeFixtureFile(t, filepath.Join(dir, "go.mod"), enableFixtureGoMod+"\nrequire "+Drivers["kafka"].Pkg+" "+Drivers["kafka"].Version+"\n")
	writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"), enableFixtureConfigToml+ConfigSections("kafka"))
	before := snapshotFixture(t, dir)

	var report bytes.Buffer
	if err := DisableTo(&report, dir, "kafka"); err != nil {
		t.Fatalf("无标记接线不应报错: %v", err)
	}
	if got := snapshotFixture(t, dir); !reflect.DeepEqual(got, before) {
		t.Errorf("无标记接线不得改动任何文件:\n%s", strings.Join(diffSnapshot(before, got), "\n"))
	}
	for _, want := range []string{"kafka", "标记", "手工"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("报告应说明 %q:\n%s", want, report.String())
		}
	}
	for _, step := range ManualTeardownSteps("kafka") {
		if !strings.Contains(report.String(), step) {
			t.Errorf("报告应含手工步骤 %q:\n%s", step, report.String())
		}
	}

	// 标准输出形态同语义（不报错、不改文件）
	captureStdout(t, func() {
		if err := Disable(dir, "kafka"); err != nil {
			t.Errorf("Disable 不应报错: %v", err)
		}
	})
	if got := snapshotFixture(t, dir); !reflect.DeepEqual(got, before) {
		t.Errorf("Disable 不得改动任何文件")
	}
}

// TestDisableWithoutBlocksCleansLeftovers 归属清空时 engines.go 里该引擎的
// 注册块已经一处不剩（被手工删过）：engines.go 不动，只清理遗留的配置段与
// 驱动依赖，报告如实说明接线已不在（真跑 go mod tidy）。
func TestDisableWithoutBlocksCleansLeftovers(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的拆除验证")
	}
	dir := writeEnableFixture(t)
	writeFixtureFile(t, filepath.Join(dir, "go.mod"), enableFixtureGoMod+"\nrequire "+Drivers["kafka"].Pkg+" "+Drivers["kafka"].Version+"\n")
	writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"), enableFixtureConfigToml+ConfigSections("kafka"))

	var report bytes.Buffer
	if err := DisableTo(&report, dir, "kafka"); err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("清理遗留失败: %v", err)
	}
	if got := readFixtureFile(t, filepath.Join(dir, EnginesRelPath)); got != enginesV2Fixture {
		t.Errorf("engines.go 已无该引擎的注册块，不应改动:\n%s", got)
	}
	if got := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml")); got != enableFixtureConfigToml {
		t.Errorf("遗留的配置段应删除:\n%s", got)
	}
	goModSrc := readFixtureFile(t, filepath.Join(dir, "go.mod"))
	if _, ok := goModRequireVersion(goModSrc, Drivers["kafka"].Pkg); ok {
		t.Errorf("遗留的驱动依赖应移除:\n%s", goModSrc)
	}
	for _, want := range []string{"kafka", "已无它的注册块", "go mod tidy"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("报告应含 %q:\n%s", want, report.String())
		}
	}
}

// TestDisablePartialMarker 部分注册块带标记：只拆带标记的，不带的保留；
// 引擎没有彻底离线，import 行、配置段与依赖都不动，报告说明保留原因。
func TestDisablePartialMarker(t *testing.T) {
	dir := t.TempDir()
	src, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	// 生产块上的标记被手改掉：只剩消费块归 mooth 管理
	src = strings.Replace(src, "\t// "+engineMarker("kafka")+"\n\tmqhelper.RegisterProducer(", "\tmqhelper.RegisterProducer(", 1)
	writeFixtureFile(t, filepath.Join(dir, EnginesRelPath), src)
	writeFixtureFile(t, filepath.Join(dir, "go.mod"), enableFixtureGoMod+"\nrequire "+Drivers["kafka"].Pkg+" "+Drivers["kafka"].Version+"\n")
	writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"), enableFixtureConfigToml+ConfigSections("kafka"))

	var report bytes.Buffer
	if err := DisableTo(&report, dir, "kafka"); err != nil {
		t.Fatalf("部分带标记的接线拆除失败: %v", err)
	}
	enginesSrc := readFixtureFile(t, filepath.Join(dir, EnginesRelPath))
	if strings.Contains(enginesSrc, `mqhelper.RegisterEngine("kafka"`) || strings.Contains(enginesSrc, engineMarker("kafka")) {
		t.Errorf("带标记的消费块应删除:\n%s", enginesSrc)
	}
	if !strings.Contains(enginesSrc, `mqhelper.RegisterProducer("kafka"`) || !strings.Contains(enginesSrc, engineImports["kafka"]) {
		t.Errorf("不带标记的生产块与 import 行应保留:\n%s", enginesSrc)
	}
	if !strings.Contains(readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml")), "[consumer.kafka]") {
		t.Errorf("引擎未彻底离线时配置段应保留")
	}
	for _, want := range []string{"1 处", "不带", "手工"} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("报告应含 %q:\n%s", want, report.String())
		}
	}
	if strings.Contains(report.String(), "已执行 go mod tidy") {
		t.Errorf("引擎未彻底离线时不应执行 go mod tidy:\n%s", report.String())
	}
}

// TestDisableStaleMarker 标记注释下方不是该引擎的注册块（文件被手改）：
// 报错且不改动任何文件。
func TestDisableStaleMarker(t *testing.T) {
	dir := t.TempDir()
	src := strings.Replace(enginesV2Fixture, "\t// NOTE: 新消费引擎注册块加在此处之前",
		"\t// "+engineMarker("kafka")+"\n\tcustom := 1\n\t_ = custom\n\n\t// NOTE: 新消费引擎注册块加在此处之前", 1)
	writeFixtureFile(t, filepath.Join(dir, EnginesRelPath), src)
	before := readFixtureFile(t, filepath.Join(dir, EnginesRelPath))

	var report bytes.Buffer
	err := DisableTo(&report, dir, "kafka")
	if err == nil || !strings.Contains(err.Error(), "标记") {
		t.Fatalf("失效的标记应报错, got %v", err)
	}
	if got := readFixtureFile(t, filepath.Join(dir, EnginesRelPath)); got != before {
		t.Errorf("报错时不得改动 engines.go:\n%s", got)
	}
}

// TestDisableMarkerNotOnOwnLine 标记注释被挪到上一行的行尾（那一行是使用者写的
// 一条语句）：标记不再独占一行，按报错处理且不改动任何文件——若仍照「注册块
// 上一行」整行删除，使用者的那条语句会被一并删掉，而删完的文件语法合法、会落盘。
func TestDisableMarkerNotOnOwnLine(t *testing.T) {
	dir := t.TempDir()
	src, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	moved := "\t_ = \"kafka\" // " + engineMarker("kafka") + "\n"
	src = strings.Replace(src, "\t// "+engineMarker("kafka")+"\n\tmqhelper.RegisterEngine(", moved+"\tmqhelper.RegisterEngine(", 1)
	if !strings.Contains(src, moved) {
		t.Fatal("夹具里应有被挪到语句行尾的标记")
	}
	writeFixtureFile(t, filepath.Join(dir, EnginesRelPath), src)
	before := snapshotFixture(t, dir)

	var report bytes.Buffer
	err = DisableTo(&report, dir, "kafka")
	if err == nil || !strings.Contains(err.Error(), "标记") {
		t.Errorf("标记不独占一行应报含「标记」的错误, got %v", err)
	}
	if got := snapshotFixture(t, dir); !reflect.DeepEqual(got, before) {
		t.Errorf("报错时不得改动任何文件（上一行的语句必须原样保留）:\n%s", strings.Join(diffSnapshot(before, got), "\n"))
	}
	if _, _, err := MarkedBlocks(src, "kafka"); err == nil {
		t.Error("MarkedBlocks 对不独占一行的标记应报错（预演据此如实列出）")
	}
}

// TestPlanTeardownMarkerBelowUserComment 标记注释上方多了一行使用者写的注释
// （与标记连成一组）：标记仍是这个注册块的标记，拆除照常进行，只删标记行与
// 注册块，使用者的注释原样保留。
func TestPlanTeardownMarkerBelowUserComment(t *testing.T) {
	src, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	userComment := "\t// kafka 消费注册的说明\n"
	src = strings.Replace(src, "\t// "+engineMarker("kafka")+"\n\tmqhelper.RegisterEngine(",
		userComment+"\t// "+engineMarker("kafka")+"\n\tmqhelper.RegisterEngine(", 1)

	plan, err := planTeardown(src, "kafka")
	if err != nil {
		t.Fatalf("标记上方有使用者的注释时拆除不应报错: %v", err)
	}
	if want := []string{"消费", "生产"}; !reflect.DeepEqual(plan.blocks, want) {
		t.Errorf("两个注册块都带标记，应都拆除, got %v", plan.blocks)
	}
	want := strings.Replace(enginesV2Fixture, "\t// NOTE: 新消费引擎注册块加在此处之前",
		userComment+"\n\t// NOTE: 新消费引擎注册块加在此处之前", 1)
	if plan.src != want {
		t.Errorf("拆除结果应只少了标记行、注册块与 import 行（使用者的注释保留）:\n--- 期望 ---\n%s--- 实际 ---\n%s", want, plan.src)
	}
}

// TestPlanTeardownImportLinesOnlyInDecl import 行的删除只认 import 声明里的行：
// 注册块上方出现与驱动 import 路径相同的带引号内容（使用者的字符串字面量）
// 不是 import，拆除后必须原样保留。
func TestPlanTeardownImportLinesOnlyInDecl(t *testing.T) {
	src, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	statement := "\tdriver := \"" + Drivers["kafka"].Pkg + "\"\n\t_ = driver\n\n"
	src = strings.Replace(src, "\t// NOTE: 新消费引擎注册块加在此处之前",
		statement+"\t// NOTE: 新消费引擎注册块加在此处之前", 1)

	plan, err := planTeardown(src, "kafka")
	if err != nil {
		t.Fatalf("拆除失败: %v", err)
	}
	if !strings.Contains(plan.src, statement) {
		t.Errorf("import 声明之外与 import 路径相同的内容应保留:\n%s", plan.src)
	}
	if strings.Contains(plan.src, engineImports["kafka"]) {
		t.Errorf("不再被引用的 import 行应删除:\n%s", plan.src)
	}
}

// TestDisableErrors 未知引擎、engines.go 不在（非模板仓根）报错。
func TestDisableErrors(t *testing.T) {
	dir := t.TempDir()
	if err := Disable(dir, "nats"); err == nil {
		t.Error("未知引擎应报错")
	}
	if err := Disable(dir, "kafka"); err == nil || !strings.Contains(err.Error(), "非模板仓根") {
		t.Errorf("engines.go 不在应报非模板仓根, got %v", err)
	}
}

// TestRemoveConfigSections 配置段删除：引擎段及其子表删除，相邻段与相邻段
// 的说明注释保留；返回的清单按文件列出实际删掉的段；文件尾部的段删除后以
// 空行收尾（与启用前一致）；两份配置文件各自处理，不存在的文件与没有该段
// 的文件零改动。
func TestRemoveConfigSections(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "storage", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	example := "[consumer]\nengine = \"kafka\"\n\n" +
		"    [consumer.redis]\n    db = 3\n\n" +
		"    [consumer.kafka]\n    addrs = [\"127.0.0.1:9092\"]\n\n" +
		"    [consumer.kafka.ssl]\n    enable = true\n\n" +
		"    # 生产侧\n" +
		"    [producer.redis]\n    db = 3\n\n" +
		"    [producer.kafka]\n    addrs = [\"127.0.0.1:9092\"]\n"
	writeFixtureFile(t, filepath.Join(cfgDir, "config.example.toml"), example)
	// config.toml：只有生产段，且不在文件尾
	local := "[producer]\nengine = \"redis\"\n\n    [producer.kafka]\n    addrs = [\"127.0.0.1:9092\"]\n\n[app]\nid = \"x\"\n"
	writeFixtureFile(t, filepath.Join(cfgDir, "config.toml"), local)

	removed, err := removeConfigSections(dir, "kafka")
	if err != nil {
		t.Fatalf("删除配置段失败: %v", err)
	}
	wantRemoved := []configRemoval{
		{"storage/config/config.example.toml", []string{"[consumer.kafka]", "[producer.kafka]"}},
		{"storage/config/config.toml", []string{"[producer.kafka]"}},
	}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Errorf("删掉的段应按文件列出, got %v, 期望 %v", removed, wantRemoved)
	}
	wantExample := "[consumer]\nengine = \"kafka\"\n\n" +
		"    [consumer.redis]\n    db = 3\n\n" +
		"    # 生产侧\n" +
		"    [producer.redis]\n    db = 3\n\n"
	if got := readFixtureFile(t, filepath.Join(cfgDir, "config.example.toml")); got != wantExample {
		t.Errorf("config.example.toml 删段后不符:\n--- 期望 ---\n%s--- 实际 ---\n%s", wantExample, got)
	}
	wantLocal := "[producer]\nengine = \"redis\"\n\n[app]\nid = \"x\"\n"
	if got := readFixtureFile(t, filepath.Join(cfgDir, "config.toml")); got != wantLocal {
		t.Errorf("config.toml 删段后不符:\n--- 期望 ---\n%s--- 实际 ---\n%s", wantLocal, got)
	}

	// 该引擎已无配置段：零改动
	removed, err = removeConfigSections(dir, "kafka")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 0 {
		t.Errorf("没有配置段时不应报告改动, got %v", removed)
	}
	if got := describeConfigRemoval(removed); got != "" {
		t.Errorf("没有删除时报告正文应为空, got %q", got)
	}
	if got := readFixtureFile(t, filepath.Join(cfgDir, "config.example.toml")); got != wantExample {
		t.Errorf("没有配置段时文件不得改写:\n%s", got)
	}
}

// TestRemoveConfigSectionsAtFileEnd 引擎段是文件最后一段内容（连带启用把配置段
// 追加在文件尾）：拆除后文件的收尾与启用前一致。模板的配置文件以空行结尾，
// 启用再拆除一个来回之后不应因此多出一条与引擎无关的差异。
func TestRemoveConfigSectionsAtFileEnd(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "storage", "config")
	base := "[consumer]\nengine = \"redis\"\n\n[producer]\nengine = \"redis\"\n\n" // 与模板一致：空行结尾
	writeFixtureFile(t, filepath.Join(cfgDir, "config.example.toml"), base)

	// 启用侧的追加（既有内容与引擎段之间空一行）
	if err := appendConfigSections(dir, "kafka"); err != nil {
		t.Fatalf("追加配置段失败: %v", err)
	}
	changed, err := removeConfigSections(dir, "kafka")
	if err != nil {
		t.Fatalf("删除配置段失败: %v", err)
	}
	if len(changed) != 1 {
		t.Errorf("config.example.toml 应有改动, got %v", changed)
	}
	if got := readFixtureFile(t, filepath.Join(cfgDir, "config.example.toml")); got != base {
		t.Errorf("启用再拆除后应与启用前逐字一致:\n--- 期望 ---\n%s--- 实际 ---\n%s", base, got)
	}
}

// TestRemoveConfigSectionsHeaderComment 段头带行尾注释（[consumer.kafka] # 说明）时
// 段照常删除——启用侧写入的段头不带注释，手写过注释的段不能因此漏删。
func TestRemoveConfigSectionsHeaderComment(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "storage", "config")
	example := "[consumer]\nengine = \"kafka\"\n\n" +
		"    [consumer.kafka] # kafka 驱动\n    addrs = [\"127.0.0.1:9092\"]\n\n" +
		"    [consumer.kafka.ssl] # TLS\n    enable = true\n\n" +
		"[app]\nid = \"x\"\n"
	writeFixtureFile(t, filepath.Join(cfgDir, "config.example.toml"), example)

	if _, err := removeConfigSections(dir, "kafka"); err != nil {
		t.Fatalf("删除配置段失败: %v", err)
	}
	want := "[consumer]\nengine = \"kafka\"\n\n[app]\nid = \"x\"\n"
	if got := readFixtureFile(t, filepath.Join(cfgDir, "config.example.toml")); got != want {
		t.Errorf("段头带行尾注释时引擎段应照常删除:\n--- 期望 ---\n%s--- 实际 ---\n%s", want, got)
	}
}

// TestDescribeConfigRemoval 配置段删除的报告正文：各文件删掉的段相同时合并成
// 一句；不同时按文件分列，只写各文件实际删掉的段。
func TestDescribeConfigRemoval(t *testing.T) {
	both := []string{"[consumer.kafka]", "[producer.kafka]"}
	cases := []struct {
		name    string
		removed []configRemoval
		want    string
	}{
		{"各文件删掉的段相同", []configRemoval{{"a.toml", both}, {"b.toml", both}},
			"删除 a.toml、b.toml 的 [consumer.kafka]、[producer.kafka] 段"},
		{"各文件删掉的段不同", []configRemoval{{"a.toml", both}, {"b.toml", []string{"[producer.kafka]"}}},
			"删除 a.toml 的 [consumer.kafka]、[producer.kafka] 段；b.toml 的 [producer.kafka] 段"},
		{"只有一个文件", []configRemoval{{"b.toml", []string{"[producer.kafka]"}}},
			"删除 b.toml 的 [producer.kafka] 段"},
	}
	for _, c := range cases {
		if got := describeConfigRemoval(c.removed); got != c.want {
			t.Errorf("%s: 报告正文 = %q, 期望 %q", c.name, got, c.want)
		}
	}
}

// TestDisableReportsRemovedSectionsOnly 拆除报告里的配置段按实际删掉的写：两份
// 配置文件里的引擎段不一定齐备，一份文件只删了生产段时，报告不能写成消费段也
// 删了（真跑 go mod tidy）。
func TestDisableReportsRemovedSectionsOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的拆除验证")
	}
	dir := writeEnableFixture(t)
	writeFixtureFile(t, filepath.Join(dir, "go.mod"), enableFixtureGoMod+"\nrequire "+Drivers["kafka"].Pkg+" "+Drivers["kafka"].Version+"\n")
	// config.example.toml 两个段都有；config.toml 只有生产段
	writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"), enableFixtureConfigToml+ConfigSections("kafka"))
	writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), enableFixtureConfigToml+configProduceSections["kafka"])

	var report bytes.Buffer
	if err := DisableTo(&report, dir, "kafka"); err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("拆除失败: %v", err)
	}
	for _, want := range []string{
		"config.example.toml 的 [consumer.kafka]、[producer.kafka] 段",
		"config.toml 的 [producer.kafka] 段",
	} {
		if !strings.Contains(report.String(), want) {
			t.Errorf("报告应按文件写明实际删掉的段 %q:\n%s", want, report.String())
		}
	}
	if strings.Contains(report.String(), "config.toml 的 [consumer.kafka]") {
		t.Errorf("config.toml 里没有消费段，报告不得写成已删:\n%s", report.String())
	}
	if got := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml")); got != enableFixtureConfigToml {
		t.Errorf("config.toml 的生产段应删除:\n%s", got)
	}
	if got := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml")); got != enableFixtureConfigToml {
		t.Errorf("config.example.toml 两个段都应删除:\n%s", got)
	}
}

// readFixtureFile 读夹具文件全文（失败即 Fatal）。
func readFixtureFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeFixtureFile 落夹具文件（父目录一并创建；失败即 Fatal）。
func writeFixtureFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshotFixture 夹具目录下全部文件的内容快照（相对路径 → 内容），用于
// 「零改动」断言。
func snapshotFixture(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		snap[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// diffSnapshot 两份快照的差异文件清单（断言失败信息用）。
func diffSnapshot(before, after map[string]string) []string {
	var diffs []string
	for path, src := range before {
		if after[path] != src {
			diffs = append(diffs, path+": "+src+" -> "+after[path])
		}
	}
	for path, src := range after {
		if _, ok := before[path]; !ok {
			diffs = append(diffs, path+": <无> -> "+src)
		}
	}
	return diffs
}
