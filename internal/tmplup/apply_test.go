package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkTree 在 root 下按 map 造文件树。
func mkTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// readTree 读 root 全部文件内容（斜杠相对键）。
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestApplyReceiveDelete 应用器核心：Q1 替换、Q3 删除、其余动作不动。
func TestApplyReceiveDelete(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	mkTree(t, repo, map[string]string{
		"go.mod":           "module server-api\n",
		"internal/a.go":    "old",
		"internal/gone.go": "tobedeleted",
		"internal/kept.go": "user",
	})
	mkTree(t, up, map[string]string{
		"go.mod":        "module server-api\n",
		"internal/a.go": "new",
	})

	cls := Classify(
		map[string]string{"internal/a.go": "old", "internal/gone.go": "tobedeleted"},
		map[string]string{"internal/a.go": "old", "internal/gone.go": "tobedeleted", "internal/kept.go": "user"},
		map[string]string{"internal/a.go": "new"},
		ClassifyOptions{},
	)
	res, err := Apply(repo, up, cls, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := readTree(t, repo)
	if got["internal/a.go"] != "new" {
		t.Fatalf("Q1 应替换, 实得 %q", got["internal/a.go"])
	}
	if _, ok := got["internal/gone.go"]; ok {
		t.Fatal("Q3 应删除")
	}
	if got["internal/kept.go"] != "user" {
		t.Fatalf("非接收动作不应动: %q", got["internal/kept.go"])
	}
	if len(res.Received) != 1 || res.Received[0] != "internal/a.go" {
		t.Fatalf("Received = %v", res.Received)
	}
	if len(res.Deleted) != 1 || res.Deleted[0] != "internal/gone.go" {
		t.Fatalf("Deleted = %v", res.Deleted)
	}
}

// TestApplyDryRun 干跑零写盘。
func TestApplyDryRun(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	mkTree(t, repo, map[string]string{"go.mod": "module server-api\n", "internal/a.go": "old", "internal/gone.go": "x"})
	mkTree(t, up, map[string]string{"go.mod": "module server-api\n", "internal/a.go": "new"})
	before := readTree(t, repo)

	cls := Classify(
		map[string]string{"internal/a.go": "x", "internal/gone.go": "x"},
		before,
		map[string]string{"internal/a.go": "new"},
		ClassifyOptions{},
	)
	if _, err := Apply(repo, up, cls, ApplyOptions{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if after := readTree(t, repo); len(after) != len(before) {
		t.Fatalf("干跑不应写盘: %v vs %v", after, before)
	}
}

// TestBackupRestoreRoundTrip 备份恢复：升级（替换+删除+新增）后恢复，
// 逐文件回到升级前形态（删除复活、新增消失）。
func TestBackupRestoreRoundTrip(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	original := map[string]string{
		"go.mod":           "module server-api\n",
		"internal/a.go":    "v1",
		"internal/gone.go": "victim",
	}
	mkTree(t, repo, original)
	mkTree(t, up, map[string]string{"go.mod": "module server-api\n", "internal/a.go": "v2", "internal/new.go": "brandnew"})

	cls := Classify(
		map[string]string{"internal/a.go": "v1", "internal/gone.go": "victim"},
		original,
		map[string]string{"internal/a.go": "v2", "internal/new.go": "brandnew"},
		ClassifyOptions{},
	)
	affected := append([]string{}, cls.Decisions[0].Path)
	_ = affected
	paths := map[string]bool{}
	for _, d := range cls.Decisions {
		if d.Action == ActReceive || d.Action == ActDelete {
			paths[d.Path] = true
		}
	}
	backupDir, err := BackupTree(repo, keysOf(paths))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply(repo, up, cls, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreTree(repo, backupDir, res.Received); err != nil {
		t.Fatal(err)
	}
	after := readTree(t, repo)
	if after["internal/a.go"] != "v1" {
		t.Fatalf("恢复应回到 v1, 实得 %q", after["internal/a.go"])
	}
	if after["internal/gone.go"] != "victim" {
		t.Fatal("恢复应复活删除文件")
	}
	if _, ok := after["internal/new.go"]; ok {
		t.Fatal("恢复应移除升级新增文件")
	}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestReplayConfigValues 值回放：既有段零触碰（注释保值）、新增段追加、
// 无 config 不创建。
func TestReplayConfigValues(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	oursCfg := "# 我的注释\n[app]\nname = \"mine\"\n"
	mkTree(t, repo, map[string]string{"storage/config/config.toml": oursCfg})
	mkTree(t, up, map[string]string{
		"storage/config/config.example.toml": "[app]\nname = \"demo\"\n\n[newsection]\nkey = \"v\"\n",
	})
	if err := ReplayConfigValues(repo, up); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, repo)["storage/config/config.toml"]
	if !containsStr(got, "# 我的注释") || !containsStr(got, "name = \"mine\"") {
		t.Fatalf("既有段应零触碰: %q", got)
	}
	if !containsStr(got, "[newsection]") || !containsStr(got, "key = \"v\"") {
		t.Fatalf("新增段应追加: %q", got)
	}

	// 无 config：不创建
	repo2 := t.TempDir()
	up2 := t.TempDir()
	mkTree(t, up2, map[string]string{"storage/config/config.example.toml": "[a]\n"})
	if err := ReplayConfigValues(repo2, up2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo2, "storage/config/config.toml")); !os.IsNotExist(err) {
		t.Fatal("缺 config 不应创建")
	}
}

func containsStr(s, sub string) bool {
	return strings.Contains(s, sub)
}
