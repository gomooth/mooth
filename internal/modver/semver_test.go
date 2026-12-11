package modver

import "testing"

func TestLatestExcludesPrerelease(t *testing.T) {
	if got := Latest([]string{"0.2.0", "0.10.0", "1.0.0-beta.1", "0.9.0"}); got != "0.10.0" {
		t.Fatalf("Latest = %q, 期望 0.10.0", got)
	}
	if got := Latest([]string{"1.0.0-beta.1"}); got != "" {
		t.Fatalf("Latest(纯预发布) = %q, 期望空串", got)
	}
	if got := Latest(nil); got != "" {
		t.Fatalf("Latest(nil) = %q, 期望空串", got)
	}
}

func TestCompareAndSince(t *testing.T) {
	if got := Compare("0.10.0", "0.9.0"); got != 1 {
		t.Fatalf("Compare(0.10.0,0.9.0) = %d, 期望 1", got)
	}
	got := Since([]string{"0.1.0", "0.2.0", "0.9.0", "0.10.0", "1.0.0-beta.1"}, "0.2.0")
	want := []string{"0.9.0", "0.10.0"}
	if len(got) != len(want) {
		t.Fatalf("Since = %v, 期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Since = %v, 期望 %v", got, want)
		}
	}
}

func TestNextAndBumpKind(t *testing.T) {
	cases := []struct{ prev, bump, want string }{
		{"0.1.2", "patch", "0.1.3"},
		{"0.1.2", "minor", "0.2.0"},
		{"0.1.2", "major", "1.0.0"},
	}
	for _, c := range cases {
		got, err := Next(c.prev, c.bump)
		if err != nil || got != c.want {
			t.Fatalf("Next(%q,%q) = (%q,%v), 期望 (%q,nil)", c.prev, c.bump, got, err, c.want)
		}
	}
	if got, err := Next("", "patch"); err == nil {
		t.Fatalf("Next(\"\",patch) = (%q,nil), 期望报错", got)
	}
	kinds := []struct{ prev, next, want string }{
		{"0.1.2", "0.1.3", "patch"},
		{"0.1.2", "0.2.0", "minor"},
		{"0.9.0", "1.0.0", "major"},
	}
	for _, c := range kinds {
		if got := BumpKind(c.prev, c.next); got != c.want {
			t.Fatalf("BumpKind(%q,%q) = %q, 期望 %q", c.prev, c.next, got, c.want)
		}
	}
}

func TestCheckBump(t *testing.T) {
	// breaking 报错 / 通过组
	if err := CheckBump("0.1.0", "0.1.2", true); err == nil {
		t.Fatal("CheckBump(0.1.0,0.1.2,breaking) 期望报错")
	}
	if err := CheckBump("0.1.0", "0.2.0", true); err != nil {
		t.Fatalf("CheckBump(0.1.0,0.2.0,breaking) = %v, 期望通过", err)
	}
	if err := CheckBump("0.1.0", "0.1.0", false); err == nil {
		t.Fatal("CheckBump(0.1.0,0.1.0) 期望报错（须大于）")
	}
	if err := CheckBump("1.2.0", "1.3.0", true); err == nil {
		t.Fatal("CheckBump(1.2.0,1.3.0,breaking) 期望报错")
	}
	if err := CheckBump("1.2.0", "2.0.0", true); err != nil {
		t.Fatalf("CheckBump(1.2.0,2.0.0,breaking) = %v, 期望通过", err)
	}
	if err := CheckBump("1.2.0", "1.2.1", false); err != nil {
		t.Fatalf("CheckBump(1.2.0,1.2.1,非breaking) = %v, 期望通过", err)
	}
}

func TestMajorAndPrerelease(t *testing.T) {
	if got := Major("0.1.0"); got != 0 {
		t.Fatalf("Major(0.1.0) = %d, 期望 0", got)
	}
	if got := Major("x"); got != -1 {
		t.Fatalf("Major(x) = %d, 期望 -1", got)
	}
	if !IsPrerelease("1.0.0-beta.1") {
		t.Fatal("IsPrerelease(1.0.0-beta.1) 期望 true")
	}
	if IsPrerelease("1.0.0") {
		t.Fatal("IsPrerelease(1.0.0) 期望 false")
	}
}

// TestLatestAll 含预发布的全量最大值：预发布版也是已发布事实，取最大值不
// 排除（发布链「目标须大于全部已有 tag」与声明对拍的基准）。
func TestLatestAll(t *testing.T) {
	if got := LatestAll([]string{"0.2.0", "0.3.0-beta.1", "0.1.0"}); got != "0.3.0-beta.1" {
		t.Fatalf("LatestAll = %q, 期望 0.3.0-beta.1", got)
	}
	if got := LatestAll([]string{"1.1.0-beta.1", "1.0.0"}); got != "1.1.0-beta.1" {
		t.Fatalf("LatestAll = %q, 期望 1.1.0-beta.1", got)
	}
	if got := LatestAll([]string{"0.2.0", "0.1.0"}); got != "0.2.0" {
		t.Fatalf("LatestAll(纯正式) = %q, 期望 0.2.0", got)
	}
	if got := LatestAll(nil); got != "" {
		t.Fatalf("LatestAll(nil) = %q, 期望空串", got)
	}
	if got := LatestAll([]string{"not-a-version"}); got != "" {
		t.Fatalf("LatestAll(非法版本) = %q, 期望空串", got)
	}
}
