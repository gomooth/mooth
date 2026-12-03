package marketmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeMetaFile 写临时市场仓根下的元数据文件。
func writeMetaFile(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, metaFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestParseMarketMeta(t *testing.T) {
	// 全字段：数组形态 + 注释行 + 空行 + 行尾注释
	root := writeMetaFile(t, `
# 市场仓基线元数据
upstream = "https://github.com/gomooth/quick-server-template.git"

baseline = "b6a3920aa11bb22cc33dd44ee55ff6677aabbccd"
overlay = [
    "README.md",
    "modules/rbac",  # 行尾注释
]
`)
	meta, err := LoadMarketMeta(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta == nil {
		t.Fatal("文件存在应返回非 nil")
	}
	if meta.Upstream != "https://github.com/gomooth/quick-server-template.git" {
		t.Errorf("upstream 解析错: %q", meta.Upstream)
	}
	if meta.Baseline != "b6a3920aa11bb22cc33dd44ee55ff6677aabbccd" {
		t.Errorf("baseline 解析错: %q", meta.Baseline)
	}
	if len(meta.Overlay) != 2 || meta.Overlay[0] != "README.md" || meta.Overlay[1] != "modules/rbac" {
		t.Errorf("overlay 解析错: %v", meta.Overlay)
	}

	// 单行多数组形态（手写解析器时代曾静默产出垃圾——标准库解析回归钉）
	root = writeMetaFile(t, "upstream = \"u\"\nbaseline = \"b\"\noverlay = [\"README.md\", \"modules/rbac\"]\n")
	meta, err = LoadMarketMeta(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Overlay) != 2 || meta.Overlay[0] != "README.md" || meta.Overlay[1] != "modules/rbac" {
		t.Errorf("单行多数组应正确解析: %v", meta.Overlay)
	}

	// 单值形态 → 类型错（严格解析：数组字段收字符串即报，fail-loud）
	root = writeMetaFile(t, "upstream = \"u\"\nbaseline = \"b\"\noverlay = \"modules/rbac\"\n")
	if _, err = LoadMarketMeta(root); err == nil {
		t.Fatal("overlay 收字符串应报类型错")
	}

	// 缺 upstream/baseline → 空串不报错（校验归 Sync 前置）
	root = writeMetaFile(t, "overlay = [\"x\"]\n")
	meta, err = LoadMarketMeta(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Upstream != "" || meta.Baseline != "" {
		t.Errorf("缺省字段应为空串: %+v", meta)
	}

	// 纯注释 → 空结构不报错
	root = writeMetaFile(t, "# 只有注释\n\n")
	meta, err = LoadMarketMeta(root)
	if err != nil || meta == nil {
		t.Fatalf("纯注释应得空结构: meta=%v err=%v", meta, err)
	}

	// 未知键 → error（拼错防呆：overlays 拼错会使 overlay 保护静默失效）
	root = writeMetaFile(t, "upstream = \"u\"\noverlays = [\"x\"]\n")
	if _, err = LoadMarketMeta(root); err == nil || !strings.Contains(err.Error(), "未知键") {
		t.Fatalf("未知键应报错: %v", err)
	}

	// 非法 TOML → error
	root = writeMetaFile(t, "garbage\n")
	if _, err = LoadMarketMeta(root); err == nil {
		t.Fatal("非法 TOML 应报错")
	}
}

func TestLoadMarketMetaMissing(t *testing.T) {
	root := t.TempDir()
	meta, err := LoadMarketMeta(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta != nil {
		t.Fatal("文件不存在应返回 (nil, nil)")
	}
}

func TestWriteMetaSurgical(t *testing.T) {
	// 手术式重写：只动 baseline 行，注释与手写排版原样保留
	root := t.TempDir()
	src := "# 顶部注释（overlay 维护纪律）\nupstream = \"u\"\n\n# baseline 由 sync 推进\nbaseline = \"oldsha\"\noverlay = [\n    \"modules/rbac\",  # 模块树\n]\n"
	if err := os.WriteFile(filepath.Join(root, metaFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeMeta(root, &MarketMeta{Upstream: "u", Overlay: []string{"modules/rbac"}}, "newsha"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, metaFile))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `baseline = "newsha"`) || strings.Contains(got, "oldsha") {
		t.Errorf("baseline 行应被替换: %q", got)
	}
	for _, want := range []string{"# 顶部注释", "# baseline 由 sync 推进", "# 模块树", "upstream = \"u\""} {
		if !strings.Contains(got, want) {
			t.Errorf("注释/排版应保值（丢失 %q）: %q", want, got)
		}
	}
}

func TestWriteMetaSurgicalDecoyRejected(t *testing.T) {
	// 多行字符串内藏伪 baseline 行 → 命中 2 处 → 报错且零改写
	// （fail-loud：绝不静默替换多处——读路径标准库解析已挡结构错，
	// 此为写路径对内容级诱饵的最后防线）
	root := t.TempDir()
	src := "upstream = \"\"\"\nu = x\nbaseline = \"decoy\"\n\"\"\"\nbaseline = \"real\"\noverlay = []\n"
	if err := os.WriteFile(filepath.Join(root, metaFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	err := writeMeta(root, &MarketMeta{}, "newsha")
	if err == nil || !strings.Contains(err.Error(), "命中 2 处") {
		t.Fatalf("诱饵形态应报错: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(root, metaFile))
	if string(data) != src {
		t.Fatal("报错形态零改写")
	}
}

func TestWriteMetaFirstWrite(t *testing.T) {
	// 文件不存在（首写）→ 带注释的规范模板
	root := t.TempDir()
	if err := writeMeta(root, &MarketMeta{Upstream: "https://example/upstream.git"}, "sha1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, metaFile))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		"# 市场仓基线元数据", "https://example/upstream.git", `baseline = "sha1"`, "overlay = []",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("首写模板应含 %q: %q", want, got)
		}
	}
}
