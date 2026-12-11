package modver

import (
	"errors"
	"testing"
)

var errFake = errors.New("版本发现失败")

func TestEvaluate(t *testing.T) {
	cases := []struct {
		name    string
		inst    Installed
		tags    []string
		tagsErr error
		want    Status
	}{
		{
			name:    "版本发现失败",
			inst:    Installed{Name: "rbac", Version: "0.2.0"},
			tagsErr: errFake,
			want:    Status{Module: "rbac", Version: "0.2.0", State: StateUnknown, Behind: -1},
		},
		{
			name: "本地形态",
			inst: Installed{Name: "rbac", Version: "local:/tmp/market"},
			tags: []string{"0.1.0", "0.2.0"},
			want: Status{Module: "rbac", Version: "local:/tmp/market", State: StateUnknown, Behind: -1},
		},
		{
			name: "旧格式基线",
			inst: Installed{Name: "rbac", Version: "v0.8.0", Format: 2},
			tags: []string{"0.1.0"},
			want: Status{Module: "rbac", Version: "v0.8.0", Latest: "0.1.0", State: StateLegacy, Behind: -1},
		},
		{
			name: "旧格式基线且市场空",
			inst: Installed{Name: "rbac", Version: "v0.8.0", Format: 2},
			want: Status{Module: "rbac", Version: "v0.8.0", State: StateUnknown, Behind: -1},
		},
		{
			name: "落后两版",
			inst: Installed{Name: "rbac", Version: "0.1.0", Ref: Tag("rbac", "0.1.0")},
			tags: []string{"0.1.0", "0.2.0", "0.3.0"},
			want: Status{Module: "rbac", Version: "0.1.0", Latest: "0.3.0", State: StateBehind, Behind: 2},
		},
		{
			name: "未发布且基于最新发布版",
			inst: Installed{Name: "rbac", Version: "0.1.0", Ref: "9abcdef0123456789abcdef0123456789abcdef0"},
			tags: []string{"0.1.0"},
			want: Status{Module: "rbac", Version: "0.1.0", Latest: "0.1.0", State: StateUnreleased, Behind: -1, Head: true},
		},
		{
			name: "未发布但市场已有更新发布版",
			inst: Installed{Name: "rbac", Version: "0.1.0", Ref: "9abcdef0123456789abcdef0123456789abcdef0"},
			tags: []string{"0.1.0", "0.3.0"},
			want: Status{Module: "rbac", Version: "0.1.0", Latest: "0.3.0", State: StateUnreleased, Behind: -1, Head: true},
		},
		{
			name: "已是最新",
			inst: Installed{Name: "rbac", Version: "0.3.0", Ref: Tag("rbac", "0.3.0")},
			tags: []string{"0.1.0", "0.3.0"},
			want: Status{Module: "rbac", Version: "0.3.0", Latest: "0.3.0", State: StateLatest, Behind: 0},
		},
		{
			name: "高于市场最新",
			inst: Installed{Name: "rbac", Version: "0.4.0", Ref: Tag("rbac", "0.4.0")},
			tags: []string{"0.3.0"},
			want: Status{Module: "rbac", Version: "0.4.0", Latest: "0.3.0", State: StateLatest, Behind: 0},
		},
		{
			name: "预发布版只数正式版",
			inst: Installed{Name: "rbac", Version: "1.0.0-beta.1", Ref: Tag("rbac", "1.0.0-beta.1")},
			tags: []string{"1.0.0-beta.1", "1.0.0"},
			want: Status{Module: "rbac", Version: "1.0.0-beta.1", Latest: "1.0.0", State: StateBehind, Behind: 1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.inst, tc.tags, tc.tagsErr)
			if got != tc.want {
				t.Fatalf("Evaluate = %+v, 期望 %+v", got, tc.want)
			}
		})
	}
}

func TestDisplayAndDescribe(t *testing.T) {
	if got := Display(Installed{Name: "rbac", Version: "0.2.0", Ref: Tag("rbac", "0.2.0")}); got != "0.2.0" {
		t.Fatalf("Display = %q, 期望 0.2.0", got)
	}
	if got := Display(Installed{Name: "rbac", Version: "0.2.0", Ref: "abc"}); got != "0.2.0+head" {
		t.Fatalf("Display = %q, 期望 0.2.0+head", got)
	}
	if got := Display(Installed{Name: "rbac", Version: "local:/tmp/market"}); got != "local:/tmp/market" {
		t.Fatalf("Display = %q, 期望原样", got)
	}
	if got := Display(Installed{Name: "rbac", Version: "v0.8.0", Format: 2}); got != "v0.8.0" {
		t.Fatalf("Display = %q, 期望原样", got)
	}

	texts := map[State]string{
		StateLatest:     Describe(Status{State: StateLatest}),
		StateBehind:     Describe(Status{State: StateBehind, Behind: 2}),
		StateUnreleased: Describe(Status{State: StateUnreleased, Version: "0.2.0", Latest: "0.2.0"}),
		StateLegacy:     Describe(Status{State: StateLegacy}),
		StateUnknown:    Describe(Status{State: StateUnknown}),
	}
	want := map[State]string{
		StateLatest:     "已最新",
		StateBehind:     "可升级（落后 2 版）",
		StateUnreleased: "已装为未发布内容（基于 0.2.0，即当前最新发布版）",
		StateLegacy:     "可升级（已装为旧格式基线，无法比对版本；建议升级）",
		StateUnknown:    "无法确定最新版",
	}
	for st, got := range texts {
		if got != want[st] {
			t.Fatalf("%s 文案 = %q, 期望 %q", st, got, want[st])
		}
	}
	// Latest != Version：提示可升级并给出最新发布版
	upgrade := Describe(Status{State: StateUnreleased, Version: "0.2.0", Latest: "0.4.0"})
	if wantUpgrade := "可升级（已装为未发布内容，基于 0.2.0；最新发布 0.4.0）"; upgrade != wantUpgrade {
		t.Fatalf("unreleased 升级文案 = %q, 期望 %q", upgrade, wantUpgrade)
	}
}

// TestDescribeLatestAboveMarket 已装高于市场最新发布：文案照实写明两个版本
// （规格 §9.1）；Latest 为空串（源无 tag）时不加括注。
func TestDescribeLatestAboveMarket(t *testing.T) {
	above := Describe(Status{State: StateLatest, Version: "0.5.0", Latest: "0.4.0"})
	if want := "已最新（已装 0.5.0 高于市场最新发布 0.4.0）"; above != want {
		t.Fatalf("高于市场最新文案 = %q, 期望 %q", above, want)
	}
	if got := Describe(Status{State: StateLatest, Version: "0.4.0", Latest: "0.4.0"}); got != "已最新" {
		t.Fatalf("持平文案 = %q, 期望 已最新", got)
	}
	if got := Describe(Status{State: StateLatest, Version: "0.4.0"}); got != "已最新" {
		t.Fatalf("Latest 空串文案 = %q, 期望 不加括注的 已最新", got)
	}
}
