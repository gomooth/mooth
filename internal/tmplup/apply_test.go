package tmplup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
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
	if err := RestoreTree(repo, backupDir, res.Received, nil); err != nil {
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

// TestBackupTreeUnderDotMooth 备份目录迁入 .mooth/upgrade/backup：镜像仍在
// tree/ 下；backup/.gitignore 与 upgrade/.gitignore 两级都在（内容忽略整
// 目录），整棵 .mooth/ 树不出现在 git status 里。
func TestBackupTreeUnderDotMooth(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	mkTree(t, repo, map[string]string{"internal/a.go": "v1"})

	backupDir, err := BackupTree(repo, []string{"internal/a.go"})
	if err != nil {
		t.Fatal(err)
	}
	if backupDir != filepath.Join(repo, moothpaths.BackupDir) {
		t.Fatalf("备份目录应为 %s, 实得 %s", moothpaths.BackupDir, backupDir)
	}
	backup := readTree(t, backupDir)
	if got := backup[backupTreeDir+"/internal/a.go"]; got != "v1" {
		t.Fatalf("镜像应在 tree/ 下: %q", got)
	}
	if got := backup[".gitignore"]; got != "*" {
		t.Fatalf("backup/.gitignore 应为 *, 实得 %q", got)
	}
	upgradeIgnore, err := os.ReadFile(filepath.Join(repo, moothpaths.UpgradeDir, ".gitignore"))
	if err != nil {
		t.Fatalf("upgrade/.gitignore 应存在: %v", err)
	}
	if string(upgradeIgnore) != "*\n" {
		t.Fatalf("upgrade/.gitignore 应为 *\\n, 实得 %q", upgradeIgnore)
	}

	// .mooth/ 整棵树不出现在 git status 里（其余未跟踪文件照常列出，说明 git 在工作）
	if err := os.WriteFile(filepath.Join(repo, "foo.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, err := runGit(repo, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "?? foo.txt") {
		t.Fatalf("前提不成立，git status 应列出未跟踪的 foo.txt:\n%s", status)
	}
	if strings.Contains(status, moothpaths.Dir) {
		t.Fatalf(".mooth/ 树不应出现在 git status 里:\n%s", status)
	}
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
	if _, err := ReplayConfigValues(repo, up); err != nil {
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
	if _, err := ReplayConfigValues(repo2, up2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo2, "storage/config/config.toml")); !os.IsNotExist(err) {
		t.Fatal("缺 config 不应创建")
	}
}

// TestBackupTreeExcludesConfigAndWritesGitignore 备份不含配置文件：备份集里
// 有 storage/config/config.toml 时，备份目录里既没有它也没有它的内容副本
// （配置含数据库口令等密钥，不落盘）。备份目录带内容为 * 的 .gitignore，
// 整个目录不出现在 git status 里。仓根的 .gitignore 也在备份集里时两份
// 不相撞：备份目录自己那份仍是 *，仓根那份的内容照常备份、恢复得回。
func TestBackupTreeExcludesConfigAndWritesGitignore(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	const userConfig = "[data]\npassword = \"placeholder\"\n"
	mkTree(t, repo, map[string]string{
		"go.mod":                     "module server-api\n",
		"internal/a.go":              "v1",
		".gitignore":                 "/main\n",
		"storage/config/config.toml": userConfig,
	})
	backupSet := []string{"go.mod", "internal/a.go", ".gitignore", "storage/config/config.toml"}

	backupDir, err := BackupTree(repo, backupSet)
	if err != nil {
		t.Fatal(err)
	}
	backup := readTree(t, backupDir)
	if got := backup[".gitignore"]; got != "*" {
		t.Fatalf("备份目录应带内容为 * 的 .gitignore, 实得 %q（备份清单 %s）", got, pathsOf(backup))
	}
	for p, content := range backup {
		if strings.HasSuffix(p, "config.toml") || content == userConfig {
			t.Fatalf("配置文件及其副本不应进备份: %s", p)
		}
	}
	for p, want := range map[string]string{
		"go.mod":        "module server-api\n",
		"internal/a.go": "v1",
		".gitignore":    "/main\n",
	} {
		if got := backup[backupTreeDir+"/"+p]; got != want {
			t.Fatalf("备份里的 %s 应为 %q, 实得 %q（备份清单 %s）", p, want, got, pathsOf(backup))
		}
	}
	// 备份目录不出现在 git status 里（其余未跟踪文件照常列出，说明 git 在工作）
	status, err := runGit(repo, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "?? go.mod") {
		t.Fatalf("前提不成立，git status 应列出未跟踪的 go.mod:\n%s", status)
	}
	if strings.Contains(status, backupDirName) {
		t.Fatalf("备份目录不应出现在 git status 里:\n%s", status)
	}

	// 同一个备份目录重建后，.gitignore 仍在
	if _, err := BackupTree(repo, backupSet); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, backupDir)[".gitignore"]; got != "*" {
		t.Fatalf("重建备份目录后 .gitignore 应仍为 *, 实得 %q", got)
	}

	// 仓根 .gitignore 被改写后恢复：回到备份的内容，而不是备份目录自己那份
	mkTree(t, repo, map[string]string{".gitignore": "overwritten\n", "internal/a.go": "overwritten\n"})
	if err := RestoreTree(repo, backupDir, nil, nil); err != nil {
		t.Fatal(err)
	}
	restored := readTree(t, repo)
	for p, want := range map[string]string{".gitignore": "/main\n", "internal/a.go": "v1"} {
		if got := restored[p]; got != want {
			t.Fatalf("恢复后 %s 应为 %q, 实得 %q", p, want, got)
		}
	}
}

// TestReplayAndRestoreConfig 配置回放与恢复：回放只在文件末尾追加，并记下
// 追加前的长度；RestoreTree 据此把文件截回，内容与回放前逐字节相同——
// 配置文件不需要备份副本。
func TestReplayAndRestoreConfig(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	const ours = "# 我的注释\n[app]\nname = \"mine\"\n"
	mkTree(t, repo, map[string]string{"storage/config/config.toml": ours})
	mkTree(t, up, map[string]string{
		"storage/config/config.example.toml": "[app]\nname = \"demo\"\n\n[newsection]\nkey = \"v\"\n",
	})

	appends, err := ReplayConfigValues(repo, up)
	if err != nil {
		t.Fatal(err)
	}
	if len(appends) != 1 || appends[0].Name != "storage/config/config.toml" || appends[0].OriginalLen != int64(len(ours)) {
		t.Fatalf("回放应记下追加的文件与追加前长度, 实得 %+v", appends)
	}
	got := readTree(t, repo)["storage/config/config.toml"]
	if !strings.HasPrefix(got, ours) || len(got) == len(ours) {
		t.Fatalf("回放应只在末尾追加、原有内容不变, 实得 %q", got)
	}

	backupDir, err := BackupTree(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreTree(repo, backupDir, nil, appends); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, repo)["storage/config/config.toml"]; got != ours {
		t.Fatalf("恢复应把配置文件截回追加前, 实得 %q", got)
	}

	// 文件比追加前还短（升级期间被外部改动）：不截——截回会补零撑长
	path := filepath.Join(repo, "storage", "config", "config.toml")
	if err := os.WriteFile(path, []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreTree(repo, backupDir, nil, appends); err == nil {
		t.Fatal("文件比追加前还短时应报错, 而不是补零截回")
	}
	if data, _ := os.ReadFile(path); string(data) != "short" {
		t.Fatalf("报错时不应改动文件, 实得 %q", data)
	}

	// 没有可追加的段（示例的段都已存在）：不产生追加记录
	mkTree(t, repo, map[string]string{"storage/config/config.toml": ours + "[newsection]\nkey = \"mine\"\n"})
	appends, err = ReplayConfigValues(repo, up)
	if err != nil {
		t.Fatal(err)
	}
	if len(appends) != 0 {
		t.Fatalf("没有追加就不该有追加记录, 实得 %+v", appends)
	}

	// 升级前没有配置文件：不创建，也不产生追加记录
	repo2 := t.TempDir()
	appends, err = ReplayConfigValues(repo2, up)
	if err != nil {
		t.Fatal(err)
	}
	if len(appends) != 0 {
		t.Fatalf("升级前没有配置文件就不该有追加记录, 实得 %+v", appends)
	}
	if _, err := os.Stat(filepath.Join(repo2, "storage/config/config.toml")); !os.IsNotExist(err) {
		t.Fatalf("升级前没有配置文件时不应创建: %v", err)
	}
}

// TestRestoreConfigUnchangedIsNoOp 回放没能写进去时配置文件原样（长度与
// 追加前相同）：恢复对它无事可做，文件只读也不该被报成恢复受阻。
func TestRestoreConfigUnchangedIsNoOp(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限约束，构造不出只读文件")
	}
	repo := t.TempDir()
	up := t.TempDir()
	const ours = "[app]\nname = \"mine\"\n"
	mkTree(t, repo, map[string]string{"storage/config/config.toml": ours})
	mkTree(t, up, map[string]string{
		"storage/config/config.example.toml": "[app]\nname = \"demo\"\n\n[newsection]\nkey = \"v\"\n",
	})
	// 追加记录取自一次正常回放；随后把文件恢复原样并设为只读
	appends, err := ReplayConfigValues(repo, up)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, "storage", "config", "config.toml")
	if err := os.WriteFile(path, []byte(ours), 0o644); err != nil {
		t.Fatal(err)
	}
	backupDir, err := BackupTree(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

	if err := RestoreTree(repo, backupDir, nil, appends); err != nil {
		t.Fatalf("配置文件长度未变时恢复不应报错: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != ours {
		t.Fatalf("配置文件应原样, 实得 %q（%v）", data, err)
	}
}

// restoreConfig 恢复用例里使用者配置文件的升级前内容（占位值）。
const restoreConfig = "[app]\nname = \"mine\"\n"

// stagedUpgrade 恢复用例的升级前形态与升级动作：两个平台文件被改写、一个
// 文件新增、配置文件末尾追加一段。返回备份目录与配置追加记录。
func stagedUpgrade(t *testing.T, repo string) (backupDir string, appends []ConfigAppend) {
	t.Helper()
	mkTree(t, repo, map[string]string{
		"go.mod":                     "module server-api\n",
		"internal/a.go":              "v1\n",
		"internal/b.go":              "v1\n",
		"storage/config/config.toml": restoreConfig,
	})
	backupDir, err := BackupTree(repo, []string{"go.mod", "internal/a.go", "internal/b.go"})
	if err != nil {
		t.Fatal(err)
	}
	mkTree(t, repo, map[string]string{
		"internal/a.go":              "v2\n",
		"internal/b.go":              "v2\n",
		"internal/new.go":            "new\n",
		"storage/config/config.toml": restoreConfig + "[newsection]\nkey = \"v\"\n",
	})
	return backupDir, []ConfigAppend{{Name: configFile, OriginalLen: int64(len(restoreConfig))}}
}

// chmodForTest 改文件权限，测试结束前恢复可写（否则临时目录清理失败）。
func chmodForTest(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
}

// TestRestoreTreeAttemptsEveryStep 恢复的三步互不阻断：镜像里有一个文件拷
// 不回去时，其余文件照常拷回、升级新增的文件照常删除、配置文件照常截回；
// 拷不回的那个文件在错误里报出。
func TestRestoreTreeAttemptsEveryStep(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限约束，构造不出写失败")
	}
	repo := t.TempDir()
	backupDir, appends := stagedUpgrade(t, repo)
	chmodForTest(t, filepath.Join(repo, "internal", "a.go"), 0o444)

	err := RestoreTree(repo, backupDir, []string{"internal/new.go"}, appends)
	if err == nil {
		t.Fatal("拷不回去的文件应在错误里报出")
	}
	if !strings.Contains(err.Error(), "internal/a.go") {
		t.Fatalf("错误应报出拷不回去的文件: %v", err)
	}
	got := readTree(t, repo)
	if got["internal/b.go"] != "v1\n" {
		t.Fatalf("一个文件拷不回去不应中断其余文件的恢复, 实得 %q", got["internal/b.go"])
	}
	if _, ok := got["internal/new.go"]; ok {
		t.Fatal("删除升级新增文件这一步不应被跳过")
	}
	if got["storage/config/config.toml"] != restoreConfig {
		t.Fatalf("配置文件截回这一步不应被跳过, 实得 %q", got["storage/config/config.toml"])
	}
	if strings.Contains(err.Error(), "仍带") {
		t.Fatalf("配置文件已截回，错误不应说它末尾仍带追加的配置段: %v", err)
	}
}

// TestRestoreTreeReportsConfigLeftAppended 恢复既有一份拷不回去、配置文件又
// 截不回去（只读）：错误除了报出拷不回去的文件，还明确写出配置文件末尾仍
// 带追加的配置段与追加前的长度——配置文件没有备份副本，不写明就无从知道
// 该去截它。
func TestRestoreTreeReportsConfigLeftAppended(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限约束，构造不出写失败")
	}
	repo := t.TempDir()
	backupDir, appends := stagedUpgrade(t, repo)
	chmodForTest(t, filepath.Join(repo, "internal", "a.go"), 0o444)
	configPath := filepath.Join(repo, "storage", "config", "config.toml")
	chmodForTest(t, configPath, 0o444)

	err := RestoreTree(repo, backupDir, []string{"internal/new.go"}, appends)
	if err == nil {
		t.Fatal("拷不回去与截不回去都应在错误里报出")
	}
	msg := err.Error()
	for _, want := range []string{"internal/a.go", "配置文件", "末尾仍带", "追加的配置段", strconv.Itoa(len(restoreConfig))} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误应含 %q: %v", want, err)
		}
	}
	if data, readErr := os.ReadFile(configPath); readErr != nil || !strings.HasSuffix(string(data), "[newsection]\nkey = \"v\"\n") {
		t.Fatalf("截不回去时配置文件应原样（只读，带追加段）, 实得 %q（%v）", data, readErr)
	}
}

// TestRestoreTreeKeepsConfigFileWithoutBackup 恢复与备份对配置文件的处置
// 对称：备份不含它（口令不落副本），恢复也不会把它当作「升级新增且没有
// 备份」的文件删掉——它只是在末尾追加过，删了使用者的配置就没了。
func TestRestoreTreeKeepsConfigFileWithoutBackup(t *testing.T) {
	repo := t.TempDir()
	mkTree(t, repo, map[string]string{"storage/config/config.toml": restoreConfig})
	backupDir, err := BackupTree(repo, []string{configFile})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := readTree(t, backupDir)[backupTreeDir+"/"+configFile]; ok {
		t.Fatal("前提不成立：备份不应含配置文件的副本")
	}

	if err := RestoreTree(repo, backupDir, []string{configFile}, nil); err != nil {
		t.Fatalf("恢复不应报错: %v", err)
	}
	got, ok := readTree(t, repo)["storage/config/config.toml"]
	if !ok || got != restoreConfig {
		t.Fatalf("配置文件没有备份副本，恢复不应把它当作升级新增的文件删除, 实得 %q（存在 %v）", got, ok)
	}
}

// TestRestoreTreeSkipsDeleteWhenBackupUnreadable 备份镜像读不出来（备份目录
// 损坏）：无从判断哪些新增文件真的没有备份，删除这一步不执行——宁可留着
// 交人工核对，也不冒删错的风险；配置文件截回不依赖备份，照常执行。
func TestRestoreTreeSkipsDeleteWhenBackupUnreadable(t *testing.T) {
	repo := t.TempDir()
	backupDir, appends := stagedUpgrade(t, repo)
	if err := os.RemoveAll(filepath.Join(backupDir, backupTreeDir)); err != nil {
		t.Fatal(err)
	}

	err := RestoreTree(repo, backupDir, []string{"internal/new.go"}, appends)
	if err == nil || !strings.Contains(err.Error(), "读取备份失败") {
		t.Fatalf("备份镜像读不出来应报错: %v", err)
	}
	if _, ok := readTree(t, repo)["internal/new.go"]; !ok {
		t.Fatal("备份清单不完整时不应删除升级新增的文件")
	}
	if got := readTree(t, repo)["storage/config/config.toml"]; got != restoreConfig {
		t.Fatalf("配置文件截回不依赖备份，应照常执行, 实得 %q", got)
	}
}

func containsStr(s, sub string) bool {
	return strings.Contains(s, sub)
}

// TestRestoreTreeVerifiesPrefixDigest 截回前核对保留前缀与追加前摘要：升级
// 期间追加位置之前的内容被改过时，截回只会截出一份内容错位的文件——报错
// 说明情形、不截回（宁可不撤销，不破坏内容）。配置文件已不在盘上时单独
// 措辞（追加的段随文件消失，没有「末尾仍带」可言）。
func TestRestoreTreeVerifiesPrefixDigest(t *testing.T) {
	const ours = "[app]\nname = \"mine\"\n"
	repo := t.TempDir()
	cfg := filepath.Join(repo, "storage", "config", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(ours), 0o644); err != nil {
		t.Fatal(err)
	}
	appends := []ConfigAppend{{Name: configFile, OriginalLen: int64(len(ours)), PrefixSum: fnv64a([]byte(ours))}}

	// 升级期间追加位置之前的内容被改过：摘要不符，报错且不截回
	tampered := strings.Replace(ours, "mine", "ours", 1) + "\n[consumer]\nengine = \"redis\"\n"
	if err := os.WriteFile(cfg, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	err := RestoreTree(repo, t.TempDir(), nil, appends)
	if err == nil || !strings.Contains(err.Error(), "摘要不符") {
		t.Fatalf("追加前内容被改过应报摘要不符且不截回，实得: %v", err)
	}
	if data, _ := os.ReadFile(cfg); string(data) != tampered {
		t.Fatalf("摘要不符时不得改动文件，实得 %q", data)
	}

	// 配置文件已不在盘上：单独措辞——追加的段随文件消失，没有「末尾仍带」
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	err = RestoreTree(repo, t.TempDir(), nil, appends)
	if err == nil || !strings.Contains(err.Error(), "已不在盘上") || strings.Contains(err.Error(), "末尾仍带") {
		t.Fatalf("配置文件缺失应单独措辞，实得: %v", err)
	}
}
