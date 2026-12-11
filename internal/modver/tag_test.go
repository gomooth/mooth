package modver

import "testing"

func TestTagRoundtrip(t *testing.T) {
	if got := Tag("rbac", "0.1.0"); got != "rbac/v0.1.0" {
		t.Fatalf("Tag(rbac,0.1.0) = %q, 期望 rbac/v0.1.0", got)
	}
	if v, ok := ParseTag("rbac", "rbac/v0.1.0"); !ok || v != "0.1.0" {
		t.Fatalf("ParseTag(rbac,rbac/v0.1.0) = (%q,%v), 期望 (0.1.0,true)", v, ok)
	}
	if v, ok := ParseTag("rbac", "rbac/v1.0.0-beta.1"); !ok || v != "1.0.0-beta.1" {
		t.Fatalf("ParseTag(rbac,rbac/v1.0.0-beta.1) = (%q,%v), 期望 (1.0.0-beta.1,true)", v, ok)
	}
	for _, tag := range []string{"v0.1.0", "notify/v0.1.0", "rbac/v1.0", ""} {
		if v, ok := ParseTag("rbac", tag); ok {
			t.Fatalf("ParseTag(rbac,%q) = (%q,true), 期望 ok=false", tag, v)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := []struct {
		in          string
		wantRef     string
		wantVersion string
	}{
		{"1.2.0", "rbac/v1.2.0", "1.2.0"},
		{"v1.2.0", "rbac/v1.2.0", "1.2.0"},
		{"rbac/v1.2.0", "rbac/v1.2.0", "1.2.0"},
		{" 0.1.0 ", "rbac/v0.1.0", "0.1.0"},
	}
	for _, c := range cases {
		ref, version, head, err := Normalize("rbac", c.in)
		if err != nil || head {
			t.Fatalf("Normalize(rbac,%q) = (%q,%q,%v,%v), 期望无错且 head=false", c.in, ref, version, head, err)
		}
		if ref != c.wantRef || version != c.wantVersion {
			t.Fatalf("Normalize(rbac,%q) = (%q,%q), 期望 (%q,%q)", c.in, ref, version, c.wantRef, c.wantVersion)
		}
	}
	for _, in := range []string{"HEAD", "head"} {
		ref, version, head, err := Normalize("rbac", in)
		if err != nil || !head || ref != Head || version != "" {
			t.Fatalf("Normalize(rbac,%q) = (%q,%q,%v,%v), 期望 (HEAD,\"\",true,nil)", in, ref, version, head, err)
		}
	}
	for _, in := range []string{"V0.1.0", "1.2", "x", "1.2.3+meta", "notify/v0.1.0"} {
		ref, version, head, err := Normalize("rbac", in)
		if err == nil {
			t.Fatalf("Normalize(rbac,%q) = (%q,%q,%v,nil), 期望报错", in, ref, version, head)
		}
	}
}
