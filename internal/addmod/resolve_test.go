package addmod

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/synthmarket"
)

// buildGitRemote 构造本地 git 仓作为远端（含 rbac 模块树+模块 tag rbac/v0.9.9）。
func buildGitRemote(t *testing.T) string {
	t.Helper()
	remote := filepath.Join(t.TempDir(), "remote")
	if err := os.MkdirAll(filepath.Join(remote, "modules", "rbac"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(remote, "modules", "rbac", "module.go"),
		[]byte("package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n"), 0o644)
	os.WriteFile(filepath.Join(remote, "modules", "rbac", "langs", "zh-CN.json"), []byte("{}\n"), 0o644)
	os.MkdirAll(filepath.Join(remote, "modules", "rbac", "langs"), 0o755)

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		cmd.Dir = remote
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	run("tag", "rbac/v0.9.9")
	return remote
}

// buildSynthMarket 合成市场仓（模块 tag rbac/v0.1.0、rbac/v0.2.0、notify/v0.1.0）。
func buildSynthMarket(t *testing.T) string {
	t.Helper()
	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}
	return market
}

// gitOutOf 仓内 git 命令标准输出（断言用）。
func gitOutOf(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestResolveLocalDir 非 git 本地目录：当前内容直通（Local、Ref 空、Version
// 为声明版本）；按版本取版报错。
func TestResolveLocalDir(t *testing.T) {
	market := buildSynthMarket(t)
	plain := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plain, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-R", market+"/modules/rbac", plain+"/modules/rbac").CombinedOutput(); err != nil {
		t.Fatalf("拷贝失败: %v\n%s", err, out)
	}

	res, err := Resolve(Options{Source: plain, Name: "rbac"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dir != plain || res.Ref != "" || !res.Local || res.Version != "0.2.0" {
		t.Fatalf("非 git 本地源应直通: %+v", res)
	}

	_, err = Resolve(Options{Source: plain, Name: "rbac", Version: "0.1.0"})
	if err == nil || !strings.Contains(err.Error(), "不是 git 仓") {
		t.Fatalf("非 git 源按版本取版应报错含「不是 git 仓」: %v", err)
	}
}

// TestResolveLocalGitCurrent 本地 git 仓缺省取工作区当前内容：HEAD 恰为声明
// 版本的 tag 提交时 Ref 记 tag 名；工作区新增未打 tag 的提交后 Ref 记新 HEAD sha。
func TestResolveLocalGitCurrent(t *testing.T) {
	market := buildSynthMarket(t)

	res, err := Resolve(Options{Source: market, Name: "rbac"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref != "rbac/v0.2.0" || res.Version != "0.2.0" || res.Dir != market || res.Temp {
		t.Fatalf("HEAD 恰为 0.2.0 提交，Ref 应记 tag 名: %+v", res)
	}

	// 工作区新增一笔未打 tag 的提交
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", "service.go"),
		[]byte(synthmarket.SvcV2+"\n// 未打 tag\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "untagged"); err != nil {
		t.Fatal(err)
	}
	sha := gitOutOf(t, market, "rev-parse", "HEAD")

	res, err = Resolve(Options{Source: market, Name: "rbac"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref != sha {
		t.Fatalf("未打 tag 的 HEAD 应记 sha: got %q want %q", res.Ref, sha)
	}
}

// TestResolveLocalGitTag 本地 git 仓按模块版本取版：ExportSubtree 导出该版
// 子树到临时目录（Temp），源仓零痕迹。
func TestResolveLocalGitTag(t *testing.T) {
	market := buildSynthMarket(t)

	res, err := Resolve(Options{Source: market, Name: "rbac", Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(res.Dir)
	if !res.Temp || res.Ref != "rbac/v0.1.0" || res.Version != "0.1.0" || !res.Local {
		t.Fatalf("tag 取版形态不符: %+v", res)
	}
	svc, err := os.ReadFile(filepath.Join(res.Dir, "modules", "rbac", "service.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(svc) != synthmarket.SvcV1 {
		t.Fatalf("临时目录应是 0.1.0 处的子树:\n%s", svc)
	}
	// 源仓零痕迹
	if status := gitOutOf(t, market, "status", "--porcelain"); status != "" {
		t.Fatalf("源仓工作区应零痕迹: %q", status)
	}
}

// TestResolveRemoteLatest 远端缺省取最新发布版：模块 tag 克隆缓存（目录名含
// rbac_0.2.0）、缓存命中零克隆。
func TestResolveRemoteLatest(t *testing.T) {
	market := buildSynthMarket(t)
	cache := filepath.Join(t.TempDir(), "market")

	res, err := Resolve(Options{Name: "rbac", Remote: market, CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref != "rbac/v0.2.0" || res.Version != "0.2.0" || res.Source != market || res.Local || res.Temp {
		t.Fatalf("远端缺省应取最新发布版: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "modules", "rbac", "module.go")); err != nil {
		t.Fatalf("克隆树应含模块: %v", err)
	}
	// 缓存子目录名含模块 tag 扁平化形态
	var hit string
	err = filepath.Walk(cache, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() && strings.Contains(filepath.Base(path), "rbac_0.2.0") {
			hit = path
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if hit == "" || hit != res.Dir {
		t.Fatalf("缓存目录应含 rbac_0.2.0: res.Dir=%s walk hit=%s", res.Dir, hit)
	}
	// 二次：缓存命中零克隆（删 .git 证复用不重拉）
	if err := os.RemoveAll(filepath.Join(res.Dir, ".git")); err != nil {
		t.Fatal(err)
	}
	res2, err := Resolve(Options{Name: "rbac", Remote: market, CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(res2.Dir, ".git")); err == nil {
		t.Error("tag 形态缓存命中应零克隆")
	}
}

// TestResolveRemoteHead 远端 HEAD 形态：Ref 为 HEAD sha、Version 为声明版本；
// 主干形态每次重拉（目录存在也重新 clone）。
func TestResolveRemoteHead(t *testing.T) {
	market := buildSynthMarket(t)
	cache := filepath.Join(t.TempDir(), "market")
	sha := gitOutOf(t, market, "rev-parse", "HEAD")

	for _, v := range []string{"HEAD", "head"} {
		res, err := Resolve(Options{Name: "rbac", Remote: market, Version: v, CacheDir: cache})
		if err != nil {
			t.Fatal(err)
		}
		if res.Ref != sha || res.Version != "0.2.0" || res.Source != market {
			t.Fatalf("HEAD 形态取版不符 (v=%s): %+v", v, res)
		}
		if _, err := os.Stat(filepath.Join(res.Dir, ".git")); err != nil {
			t.Fatalf("主干形态应有克隆仓: %v", err)
		}
		// 再拉（主干形态强制刷新——删掉 .git 后应重新 clone 回来）
		if err := os.RemoveAll(filepath.Join(res.Dir, ".git")); err != nil {
			t.Fatal(err)
		}
		res2, err := Resolve(Options{Name: "rbac", Remote: market, Version: v, CacheDir: cache})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(res2.Dir, ".git")); err != nil {
			t.Errorf("主干形态应每次重拉: %v", err)
		}
	}
}

// TestResolveRemoteNoRelease 成品模块没有任何发布版时缺省取版报错并指路 HEAD。
func TestResolveRemoteNoRelease(t *testing.T) {
	market := buildSynthMarket(t)
	for _, tag := range []string{"rbac/v0.1.0", "rbac/v0.2.0"} {
		if out, err := exec.Command("git", "-C", market, "tag", "-d", tag).CombinedOutput(); err != nil {
			t.Fatalf("删 tag %s 失败: %v\n%s", tag, err, out)
		}
	}
	_, err := Resolve(Options{Name: "rbac", Remote: market, CacheDir: filepath.Join(t.TempDir(), "c")})
	if err == nil || !strings.Contains(err.Error(), "尚无发布版本") || !strings.Contains(err.Error(), "--version HEAD") {
		t.Fatalf("无发布版应报错并指路 HEAD: %v", err)
	}
}

// TestResolveRemoteMissingVersion 显式版本不在发布列表：报错含可用版本列表
// 与「整仓 tag 已退役」。
func TestResolveRemoteMissingVersion(t *testing.T) {
	market := buildSynthMarket(t)
	_, err := Resolve(Options{Name: "rbac", Remote: market, Version: "9.9.9", CacheDir: filepath.Join(t.TempDir(), "c")})
	if err == nil {
		t.Fatal("不存在的版本应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "0.1.0") || !strings.Contains(msg, "0.2.0") {
		t.Fatalf("报错应列可用版本: %v", err)
	}
	if !strings.Contains(msg, "整仓 tag") {
		t.Fatalf("报错应说明整仓 tag 已退役: %v", err)
	}
}

// TestResolveRemotePrereleaseNotDefault 预发布版不被缺省选中，显式可取。
func TestResolveRemotePrereleaseNotDefault(t *testing.T) {
	market := buildSynthMarket(t)
	// 追加 rbac/v1.0.0-beta.1（预发布）
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", "service.go"),
		[]byte(synthmarket.SvcV2+"\n// beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "beta"); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Tag(market, "rbac", "1.0.0-beta.1"); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "market")

	res, err := Resolve(Options{Name: "rbac", Remote: market, CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "0.2.0" || res.Ref != "rbac/v0.2.0" {
		t.Fatalf("预发布版不应被缺省选中: %+v", res)
	}

	res, err = Resolve(Options{Name: "rbac", Remote: market, Version: "1.0.0-beta.1", CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "1.0.0-beta.1" || res.Ref != "rbac/v1.0.0-beta.1" {
		t.Fatalf("预发布版应可显式取到: %+v", res)
	}
}

// TestResolveFactory 出厂模块：缺省与 HEAD 可解析；按版本取版报错。
func TestResolveFactory(t *testing.T) {
	market := buildSynthMarket(t)
	// 往合成仓放出厂模块 account（零 requires 声明）
	if err := os.MkdirAll(filepath.Join(market, "modules", "account"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(market, "modules", "account", "module.go"),
		[]byte(synthmarket.ModuleGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(market, "modules", "account", ".mooth-module.toml"),
		[]byte("name = \"account\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "account"); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "market")

	for _, v := range []string{"", "HEAD"} {
		res, err := Resolve(Options{Name: "account", Remote: market, Version: v, CacheDir: cache})
		if err != nil {
			t.Fatalf("出厂模块 Version %q 应可解析: %v", v, err)
		}
		if res.Version != "" || res.Source != market {
			t.Fatalf("出厂模块 HEAD 取版不符: %+v", res)
		}
	}
	_, err := Resolve(Options{Name: "account", Remote: market, Version: "0.1.0", CacheDir: cache})
	if err == nil || !strings.Contains(err.Error(), "出厂模块") {
		t.Fatalf("出厂模块按版本取版应报错: %v", err)
	}
}

// TestResolveResolvedShortCircuit 已解析结果直通：零网络（远端不可达也不报错）。
func TestResolveResolvedShortCircuit(t *testing.T) {
	want := Resolved{Dir: "/tmp/whatever", Ref: "rbac/v9.9.9", Version: "9.9.9", Source: "https://example.com/m"}
	got, err := Resolve(Options{
		Name:     "rbac",
		Remote:   filepath.Join(t.TempDir(), "not-exist"),
		Version:  "9.9.9",
		Resolved: &want,
	})
	if err != nil {
		t.Fatalf("Resolved 非空应直通: %v", err)
	}
	if got != want {
		t.Fatalf("应原样返回已解析结果: got %+v want %+v", got, want)
	}
}

// TestCachedSource 远端取版的缓存命中：克隆过一次之后不联网就能拿到取版目录，与
// Resolve 用同一套缓存键；没有克隆过的版本、换了远端或取版都不命中。
func TestCachedSource(t *testing.T) {
	remote := buildGitRemote(t)
	cache := filepath.Join(t.TempDir(), "market")
	if got := CachedSource("rbac", remote, "0.9.9", cache); got != "" {
		t.Fatalf("还没有克隆过不应命中缓存: %s", got)
	}

	res, err := Resolve(Options{Name: "rbac", Remote: remote, Version: "0.9.9", CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if got := CachedSource("rbac", remote, "0.9.9", cache); got != res.Dir {
		t.Fatalf("应命中 Resolve 取回的目录 %s，实得 %q", res.Dir, got)
	}
	for _, tc := range []struct {
		name, remote, version string
	}{
		{"换了远端", filepath.Join(remote, "another"), "0.9.9"},
		{"换了取版", remote, "0.8.8"},
		{"默认分支形态没有可复用的缓存", remote, ""},
	} {
		if got := CachedSource("rbac", tc.remote, tc.version, cache); got != "" {
			t.Errorf("%s不应命中缓存，实得 %s", tc.name, got)
		}
	}
}

// TestResolveLocalGitDirtyTree 脏树不记 tag 名：子树有未提交改动时 Ref 记
// HEAD sha（head 形态）——记 tag 名会让后续升级把未提交改动当干净树覆盖。
func TestResolveLocalGitDirtyTree(t *testing.T) {
	market := buildSynthMarket(t)
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", "service.go"),
		[]byte(synthmarket.SvcV2+"\n// 未提交的本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(Options{Source: market, Name: "rbac"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ref == "rbac/v0.2.0" {
		t.Fatalf("脏树不应记 tag 名作基线 ref: %+v", res)
	}
	sha := gitOutOf(t, market, "rev-parse", "HEAD")
	if res.Ref != sha {
		t.Fatalf("脏树应记 HEAD sha: got %q want %q", res.Ref, sha)
	}
	// head 形态经 Display 展示带 +head 后缀
	if d := modver.Display(modver.Installed{Name: "rbac", Version: res.Version, Ref: res.Ref}); !strings.HasSuffix(d, "+head") {
		t.Fatalf("脏树基线展示应带 +head: %q", d)
	}
}

// TestResolveBadDeclarationFails 声明文件坏（未知键）：解析错误上抛，
// 不吞成空版本装出空版本基线。
func TestResolveBadDeclarationFails(t *testing.T) {
	market := buildSynthMarket(t)
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", ".mooth-module.toml"),
		[]byte("name = \"rbac\"\nversoin = \"0.9.9\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Resolve(Options{Source: market, Name: "rbac"})
	if err == nil || !strings.Contains(err.Error(), "未知键") {
		t.Fatalf("坏声明应报解析错误而非装出空版本: %v", err)
	}
}
