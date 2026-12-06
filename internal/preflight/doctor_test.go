package preflight

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/newmod"
)

// copyFixture 复制 fixture 到临时目录（doctor 检查只读，但变异用例要改文件，
// 不动 testdata 原件）。
func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", "qst")
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// statusOf 取指定检查项状态。
func statusOf(t *testing.T, rep Report, check string) (Status, string) {
	t.Helper()
	for _, c := range rep.Checks {
		if c.Check == check {
			return c.Status, c.Detail
		}
	}
	t.Fatalf("检查项 %q 不存在: %+v", check, rep.Checks)
	return "", ""
}

// TestDoctorHealthy 正常基座：全 ok、HasFail false（编译检查真跑 fixture）。
func TestDoctorHealthy(t *testing.T) {
	rep := RunDoctor(copyFixture(t))
	for _, check := range []string{"repo", "layout", "config", "engines", "build"} {
		if st, detail := statusOf(t, rep, check); st != StatusOK {
			t.Errorf("%s 应 ok，实际 %s: %s", check, st, detail)
		}
	}
	if rep.HasFail() {
		t.Error("健康基座不应有 fail")
	}
}

// TestDoctorVirginClone fresh clone 无 config.toml（storage/.gitignore=*）：
// config 项 warn 且指路 cp、engines 项 skip（无值可查）、编译照跑 ok、退出码
// 语义（HasFail）为 false——「全绿 = exit 0 允许 warn」（Review Focus #2）。
func TestDoctorVirginClone(t *testing.T) {
	dir := copyFixture(t)
	if err := os.Remove(filepath.Join(dir, "storage", "config", "config.toml")); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	st, detail := statusOf(t, rep, "config")
	if st != StatusWarn || !strings.Contains(detail, "cp storage/config") {
		t.Errorf("virgin config 应 warn 且指路 cp，实际 %s: %s", st, detail)
	}
	if st, _ := statusOf(t, rep, "engines"); st != StatusSkip {
		t.Errorf("virgin engines 应 skip（config 缺失无值可查），实际 %s", st)
	}
	if st, _ := statusOf(t, rep, "build"); st != StatusOK {
		t.Errorf("virgin 编译应照跑 ok，实际 %s", st)
	}
	if rep.HasFail() {
		t.Error("virgin clone 无 fail（exit 0 语义）")
	}
}

// TestDoctorMissingProducerSegment config 缺 [producer] 段：可选段缺失合法
// （懒构造，模板仓自身工作 config 就缺此段）→ config ok 且说明未配；
// producer 引擎值无源 → engines detail 该侧「未配（懒构造）」（Ruling：plan
// 矩阵行「段 warn」与 spec「[producer] 可选」冲突，spec 为准）。
func TestDoctorMissingProducerSegment(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "[producer]\nengine = \"redis\"\n", ""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	st, detail := statusOf(t, rep, "config")
	if st != StatusOK || !strings.Contains(detail, "producer") {
		t.Errorf("缺可选段 [producer] 应 ok 且说明懒构造，实际 %s: %s", st, detail)
	}
	if st, detail := statusOf(t, rep, "engines"); st != StatusOK || !strings.Contains(detail, "producer") {
		t.Errorf("producer 无值应 ok 且 detail 说明懒构造，实际 %s: %s", st, detail)
	}
	if rep.HasFail() {
		t.Error("缺可选段不应 fail")
	}
}

// TestDoctorEngineWiringGap 配置切 kafka 但 engines.go 无注册：fail 且 detail
// 点名缺哪个落点（运行时确定红——启动即报错，doctor 价值即把「启动才发现」
// 提前到「上手第一天」）。
func TestDoctorEngineWiringGap(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "[consumer]\nengine = \"redis\"", "[consumer]\nengine = \"kafka\""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	st, detail := statusOf(t, rep, "engines")
	if st != StatusFail {
		t.Fatalf("切 kafka 未接线应 fail，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "kafka") || !strings.Contains(detail, "engines.go") {
		t.Errorf("fail detail 应点名 kafka 与 engines.go 落点，实际: %s", detail)
	}
	if !rep.HasFail() {
		t.Error("接线缺口应使 HasFail 为真（exit 1）")
	}
}

// TestDoctorEngineEmptySemantics consumer engine 空 = ok（运行时归一 redis，
// 与平台行为一致）；producer engine 空 = skip（懒构造：不产消息的项目合法
// 不配）（Review Focus #5）。
func TestDoctorEngineEmptySemantics(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "engine = \"redis\"", "engine = \"\""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	// consumer 空 → ok（归一）；producer 空 → ok 但 detail 必须说懒构造
	// 未配（producer 无运行时归一——qst mqhelper
	// GetProducer 对空 engine 返回 ErrProducerNotConfigured，doctor 若称
	// 「redis 归一恒已接线」则结论与运行时相反）
	st, detail := statusOf(t, rep, "engines")
	if st != StatusOK {
		t.Errorf("consumer/producer 空值语义不应整体 fail，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "consumer: redis（空值运行时归一）") {
		t.Errorf("consumer 空值应显示归一语义，实际: %s", detail)
	}
	if !strings.Contains(detail, "producer") || !strings.Contains(detail, "懒构造") || !strings.Contains(detail, "ErrProducerNotConfigured") {
		t.Errorf("producer 空值应显示懒构造未配语义（GetProducer 将报 ErrProducerNotConfigured），实际: %s", detail)
	}
	if strings.Contains(detail, "producer: redis") {
		t.Errorf("producer 空值不得称已归一接线（与运行时相反），实际: %s", detail)
	}
	if rep.HasFail() {
		t.Error("空值合法场景无 fail")
	}
}

// TestEnginesCheckHttpsqSemanticsWarn httpsqs 投递语义警示：三落点
// 齐备时接线本身无缺口，但 httpsqs 是破坏性读无备份协议（at-most-once，
// 崩溃窗口丢消息）——engines 项升 warn 放行并输出警示行（语义事实非接线
// 缺陷，不阻断 exit 0）；接线有缺口时仍 fail 且不叠加警示行。
func TestEnginesCheckHttpsqSemanticsWarn(t *testing.T) {
	enginesSrc := "mqhelper.RegisterEngine(\"httpsqs\", nil)\n"
	goModSrc := "require github.com/gomooth/mq-httpsqs v0.9.0\n"
	cfg := "[consumer]\nengine = \"httpsqs\"\n\n[consumer.httpsqs]\naddr = \"http://localhost:1218\"\n"
	warnLine := "httpsqs 引擎投递语义为至多一次，崩溃窗口可能丢消息"

	t.Run("wired httpsqs warns semantics", func(t *testing.T) {
		st, detail := enginesCheck(cfg, enginesSrc, goModSrc)
		if st != StatusWarn {
			t.Errorf("httpsqs 接线齐备应因投递语义警示为 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, warnLine) {
			t.Errorf("detail 应含 httpsqs 投递语义警示行，实际: %s", detail)
		}
		if strings.Contains(detail, "未接线") {
			t.Errorf("三落点齐备不应报接线缺口，实际: %s", detail)
		}
	})

	t.Run("wiring gap stays fail without semantics line", func(t *testing.T) {
		st, detail := enginesCheck(cfg, "mqhelper.RegisterEngine(\"redis\", nil)\n", goModSrc)
		if st != StatusFail {
			t.Errorf("缺 engines.go 注册块应 fail，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "未接线") || !strings.Contains(detail, "engines.go") {
			t.Errorf("fail detail 应点名接线缺口，实际: %s", detail)
		}
		if strings.Contains(detail, warnLine) {
			t.Errorf("未接线不应叠加投递语义警示行，实际: %s", detail)
		}
	})
}

// TestDoctorNotQstRoot go.mod module 名不符：repo 项 fail、下游四项 skip
// （不误报一堆下游红）。
func TestDoctorNotQstRoot(t *testing.T) {
	dir := copyFixture(t)
	gm := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(gm, []byte("module foo\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	if st, _ := statusOf(t, rep, "repo"); st != StatusFail {
		t.Errorf("非模板根 repo 应 fail")
	}
	for _, check := range []string{"layout", "config", "engines", "build"} {
		if st, _ := statusOf(t, rep, check); st != StatusSkip {
			t.Errorf("%s 应 skip（依赖模板仓识别），实际 %s", check, st)
		}
	}
	if !rep.HasFail() {
		t.Error("非模板根 HasFail 为真")
	}
}

// TestDoctorLayoutDrift 模板 V7 > mooth V6：layout fail 且 detail 含可粘贴
// 重装指令全串（Review Focus #6 的 doctor 侧锚）。
func TestDoctorLayoutDrift(t *testing.T) {
	dir := copyFixture(t)
	if err := os.WriteFile(filepath.Join(dir, markFile), []byte("TEMPLATE_LAYOUT_V7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir)
	st, detail := statusOf(t, rep, "layout")
	if st != StatusFail || !strings.Contains(detail, InstallHint) {
		t.Errorf("升级方向 layout 应 fail 且含重装指令，实际 %s: %s", st, detail)
	}
}

// TestDoctorJSONSchema --json 消费契约：字段名与 status 枚举稳定（AI 消费，
// Review Focus #4）。
func TestDoctorJSONSchema(t *testing.T) {
	rep := RunDoctor(copyFixture(t))
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Mooth struct {
			ModuleVersion string `json:"module_version"`
			LayoutVersion string `json:"layout_version"`
		} `json:"mooth"`
		Checks []struct {
			Check  string `json:"check"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Mooth.LayoutVersion != newmod.TemplateLayoutVersion {
		t.Errorf("mooth.layout_version 应为 %s，实际 %q", newmod.TemplateLayoutVersion, back.Mooth.LayoutVersion)
	}
	if len(back.Checks) < 6 {
		t.Errorf("checks 应含六项，实际 %d", len(back.Checks))
	}
	valid := map[string]bool{"ok": true, "warn": true, "fail": true, "skip": true}
	for _, c := range back.Checks {
		if !valid[c.Status] {
			t.Errorf("status %q 不在 ok|warn|fail|skip 枚举", c.Status)
		}
	}
}
