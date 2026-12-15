package marketmod

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// TestE2ESyncMarketCheckGreen 真仓漂移守护哨兵：市场仓对拍本地模板仓——
// 同步后基线纪律分叉必须为零（分叉=红，即本地闸语义；落后不红）。
// 跳过档：-short 或兄弟仓不存在（独立 clone 形态）。
func TestE2ESyncMarketCheckGreen(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	gomoothRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
	market := filepath.Join(gomoothRoot, "modules")
	tmpl := filepath.Join(gomoothRoot, "quick-server-template")
	// 元数据在任一代落点（新 .mooth/market.toml / 旧根 .mooth-market.toml）
	// 都算市场仓形态——哨兵不得因旧布局静默跳过
	metaRel, _ := moothpaths.Resolve(market, moothpaths.MetaFile, moothpaths.LegacyMetaFile)
	if _, err := os.Stat(filepath.Join(market, metaRel)); err != nil {
		t.Skipf("兄弟目录无市场仓基线元数据（%s），跳过", market)
	}
	if _, err := os.Stat(filepath.Join(tmpl, "go.mod")); err != nil {
		t.Skipf("兄弟目录无模板仓（%s），跳过", tmpl)
	}

	report, err := Check(Options{
		MarketRoot: market,
		Remote:     tmpl, // 本地模板仓作上游（离线、与远端同构）
		Out:        os.Stdout,
	})
	if err != nil {
		t.Fatalf("漂移守护执行失败: %v", err)
	}
	if len(report.PinDivergence) != 0 {
		t.Fatalf("市场基线纪律分叉应为零（跑 mooth sync-market 后重试）: %v", report.PinDivergence)
	}
}
