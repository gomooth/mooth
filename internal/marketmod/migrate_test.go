package marketmod

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// TestMigrateLegacyLayoutMovesAndRewrites 迁移单元行为：搬运两件、overlay
// 行级改写（注释保值+追加）、白名单落位；.mooth-layout 不归迁移函数
// （模板送达件走同步计划的 Copies/Deletions）。
func TestMigrateLegacyLayoutMovesAndRewrites(t *testing.T) {
	root := t.TempDir()
	metaSrc := `# 市场仓基线元数据
upstream = "u"
baseline = "b"
overlay = [
    ".mooth-index.toml",  # 市场模块目录索引
    "modules/rbac",       # 成品模块树
]
`
	writeTree(t, root, map[string]string{
		".mooth-market.toml": metaSrc,
		".mooth-index.toml":  "# 索引\n[[module]]\nname = \"rbac\"\n",
		".mooth-layout":      "TEMPLATE_LAYOUT_V5\n",
	})
	meta, err := parseMarketMeta(metaSrc)
	if err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacyLayout(root, meta); err != nil {
		t.Fatal(err)
	}

	// 搬运：新位在场、旧位消失
	if data, err := os.ReadFile(filepath.Join(root, ".mooth", "market.toml")); err != nil || !strings.Contains(string(data), `baseline = "b"`) {
		t.Errorf("元数据应搬入 .mooth/market.toml: err=%v content=%q", err, string(data))
	}
	if data, err := os.ReadFile(filepath.Join(root, ".mooth", "index.toml")); err != nil || !strings.Contains(string(data), `name = "rbac"`) {
		t.Errorf("索引应搬入 .mooth/index.toml: err=%v content=%q", err, string(data))
	}
	for _, p := range []string{moothpaths.LegacyMetaFile, moothpaths.LegacyIndexFile} {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Errorf("旧落点应消失: %s err=%v", p, err)
		}
	}
	// 布局标记不归迁移函数——原样在场
	if data, err := os.ReadFile(filepath.Join(root, moothpaths.LegacyLayoutFile)); err != nil || string(data) != "TEMPLATE_LAYOUT_V5\n" {
		t.Errorf(".mooth-layout 不得由迁移函数触碰: err=%v content=%q", err, string(data))
	}

	// overlay 行级改写：换名+行尾注释保值+追加
	data, err := os.ReadFile(filepath.Join(root, ".mooth", "market.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		`".mooth/index.toml",  # 市场模块目录索引`,
		`"modules/rbac",       # 成品模块树`,
		`".mooth/.gitignore"`,
		"# 市场仓基线元数据",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("overlay 改写应保值（缺 %q）: %q", want, got)
		}
	}
	if strings.Contains(got, `".mooth-index.toml"`) {
		t.Errorf("旧索引条目应被替换: %q", got)
	}

	// in-memory overlay 同步
	if !slices.Equal(meta.Overlay, []string{".mooth/index.toml", "modules/rbac", ".mooth/.gitignore"}) {
		t.Errorf("in-memory overlay 应同步更新: %v", meta.Overlay)
	}

	// 白名单五件精确
	gitignore, err := os.ReadFile(filepath.Join(root, ".mooth", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gitignore) != gitignoreContent {
		t.Errorf("白名单内容应精确: %q", string(gitignore))
	}
}

// TestMigrateLegacyLayoutIdempotent 新布局形态幂等：字节零改写、布局标记
// 不动、白名单不重复写。
func TestMigrateLegacyLayoutIdempotent(t *testing.T) {
	root := t.TempDir()
	metaSrc := `upstream = "u"
baseline = "b"
overlay = [
    ".mooth/index.toml",
    ".mooth/.gitignore",
]
`
	writeTree(t, root, map[string]string{
		".mooth/market.toml": metaSrc,
		".mooth/index.toml":  "idx\n",
		".mooth/.gitignore":  gitignoreContent,
		".mooth-layout":      "TEMPLATE_LAYOUT_V6\n",
	})
	meta, err := parseMarketMeta(metaSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyLayout(root, meta); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".mooth", "market.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != metaSrc {
		t.Errorf("无旧文件应零改写: %q", string(data))
	}
	if !slices.Equal(meta.Overlay, []string{".mooth/index.toml", ".mooth/.gitignore"}) {
		t.Errorf("overlay 不应变化: %v", meta.Overlay)
	}
}

// TestMigrateLegacyLayoutEmptyOverlay 单行空数组的追加形态（拆行插入）。
func TestMigrateLegacyLayoutEmptyOverlay(t *testing.T) {
	root := t.TempDir()
	metaSrc := "upstream = \"u\"\nbaseline = \"b\"\noverlay = []\n"
	writeTree(t, root, map[string]string{".mooth-market.toml": metaSrc})
	meta, err := parseMarketMeta(metaSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyLayout(root, meta); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".mooth", "market.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "overlay = [\n    \".mooth/.gitignore\",") || !strings.Contains(got, "\n]\n") {
		t.Errorf("空数组应展开为多行并追加条目: %q", got)
	}
	if !slices.Equal(meta.Overlay, []string{".mooth/.gitignore"}) {
		t.Errorf("in-memory overlay 应追加: %v", meta.Overlay)
	}
}
