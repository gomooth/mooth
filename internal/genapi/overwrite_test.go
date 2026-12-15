package genapi

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// 域文件相对路径（覆盖保护用例的落点与清单断言）。
var (
	controllerFileRel = filepath.Join("modules", "order", "userapi", "product", "controller.go")
	routerFileRel     = filepath.Join("modules", "order", "userapi", "product", "router.go")
	serviceFileRel    = filepath.Join("modules", "order", "internal", "service", "user", "product", "service.go")
)

// setupOverwriteProject 预建模块树、面壳与联动资产，并进入临时项目根。
func setupOverwriteProject(t *testing.T) string {
	t.Helper()
	return setupMountProject(t, freshShell)
}

func readProjectFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", rel, err)
	}
	return string(data)
}

func writeProjectFile(t *testing.T, root, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", rel, err)
	}
}

// rewriteService 在生成结果上改写 service.go 的函数体（模拟使用者手写代码），
// 返回改写后的内容。
func rewriteService(t *testing.T, root, note string) string {
	t.Helper()
	src := readProjectFile(t, root, serviceFileRel)
	marked := strings.Replace(src, "// TODO: 实现创建逻辑", "// 手写实现（"+note+"）", 1)
	if marked == src {
		t.Fatal("fixture 替换失败：service.go 不含创建逻辑 TODO（测试自身缺陷）")
	}
	writeProjectFile(t, root, serviceFileRel, marked)
	return marked
}

// rewriteRouter 在生成结果上改写 router.go，返回改写后的内容。
func rewriteRouter(t *testing.T, root, note string) string {
	t.Helper()
	src := readProjectFile(t, root, routerFileRel)
	marked := strings.Replace(src, "api := Controller{}", "api := Controller{} // 手写（"+note+"）", 1)
	if marked == src {
		t.Fatal("fixture 替换失败：router.go 不含控制器声明行（测试自身缺陷）")
	}
	writeProjectFile(t, root, routerFileRel, marked)
	return marked
}

// readTree 记录目录树现状（文件内容与目录本身），供「零写盘」前后对拍。
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			tree[rel+string(os.PathSeparator)] = "<dir>"
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// backupSubdirs .mooth/gen-backup/ 下的子目录名（按名序）。
func backupSubdirs(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, backupRootDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// readBackup 读取某次备份目录中指定原相对路径的备份内容。
func readBackup(t *testing.T, root, subdir, rel string) string {
	t.Helper()
	return readProjectFile(t, root, filepath.Join(backupRootDir, subdir, rel))
}

// captureGenStdout 在 fn 执行期间捕获标准输出（逐文件清单与预演报告要断言）。
// 读端先行排空管道：fn 的输出超过管道缓冲（64KB）时「先写完再读」会双向卡死。
func captureGenStdout(t *testing.T, fn func()) string {
	t.Helper()
	saved := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() {
		os.Stdout = saved
		_ = r.Close()
		_ = w.Close()
	}()
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&buf, r)
	}()
	fn()
	_ = w.Close()
	<-done
	return buf.String()
}

// TestGenerateAPIRefusesDivergedFile 生成后手改 service.go 再重跑：未加覆盖确认
// 时报错，错误列出该文件与 --force 出路，文件保持手改后的内容，其余文件不动。
func TestGenerateAPIRefusesDivergedFile(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	handWritten := rewriteService(t, root, "创建逻辑")
	before := readTree(t, root)

	err := GenerateAPI(genInfo())
	if err == nil {
		t.Fatal("service.go 与生成结果不同，未加覆盖确认时重跑应报错")
	}
	if !strings.Contains(err.Error(), serviceFileRel) {
		t.Errorf("错误应列出内容不同的文件，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("错误应给出 --force 出路，实际: %v", err)
	}
	for _, other := range []string{controllerFileRel, routerFileRel} {
		if strings.Contains(err.Error(), other) {
			t.Errorf("内容相同的文件不应列入差异清单，实际: %v", err)
		}
	}
	if got := readProjectFile(t, root, serviceFileRel); got != handWritten {
		t.Errorf("被拒绝的文件应保持手改后的内容，实际:\n%s", got)
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("拒绝时不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}
}

// TestGenerateAPISameContentIsNoop 连续生成两次：第二次返回 nil，文件集合与内容
// 不变，落盘结果为空。
func TestGenerateAPISameContentIsNoop(t *testing.T) {
	root := setupOverwriteProject(t)
	first, err := GenerateAPIWithReport(genInfo())
	if err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	for _, rel := range []string{serviceFileRel, controllerFileRel, routerFileRel} {
		if !containsPath(first.Written, rel) {
			t.Errorf("首次生成应写入 %s，实际写入: %v", rel, first.Written)
		}
	}
	before := readTree(t, root)

	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("内容相同的重跑应返回 nil，实际: %v", err)
	}
	second, err := GenerateAPIWithReport(genInfo())
	if err != nil {
		t.Fatalf("内容相同的重跑应返回 nil，实际: %v", err)
	}
	if len(second.Written) != 0 {
		t.Errorf("内容相同的重跑不应有文件写入，实际: %v", second.Written)
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("内容相同的重跑后目录树应不变:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}
}

// TestGenerateAPIForceBacksUp Force 覆盖：被覆盖文件先复制到
// .mooth/gen-backup/<时间戳>/（保持相对路径）再写入；再次覆盖得到新的备份目录，
// 先前的备份保留。
func TestGenerateAPIForceBacksUp(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	generated := readProjectFile(t, root, serviceFileRel)
	force := genInfo()
	force.Force = true

	firstHandWritten := rewriteService(t, root, "第一版")
	if err := GenerateAPI(force); err != nil {
		t.Fatalf("Force 覆盖应成功，实际: %v", err)
	}
	if subs := backupSubdirs(t, root); len(subs) != 1 {
		t.Fatalf("Force 覆盖后备份目录应恰有一个子目录，实际: %v", subs)
	}
	if got := readBackup(t, root, backupSubdirs(t, root)[0], serviceFileRel); got != firstHandWritten {
		t.Errorf("备份应是覆盖前的手写内容，实际:\n%s", got)
	}
	if got := readProjectFile(t, root, serviceFileRel); got != generated {
		t.Errorf("Force 覆盖后 service.go 应为生成结果，实际:\n%s", got)
	}
	// 备份目录自带忽略规则：整个目录不出现在 git status 里——upgrade-template
	// 的工作树干净闸把未跟踪项当未提交改动，备份目录不得挡住下一次升级（含预演）
	ignore, err := os.ReadFile(filepath.Join(root, backupRootDir, ".gitignore"))
	if err != nil {
		t.Fatalf("Force 覆盖后备份目录应自带 .gitignore: %v", err)
	}
	if string(ignore) != "*" {
		t.Errorf("备份目录 .gitignore 内容应为 *，实际 %q", ignore)
	}

	secondHandWritten := rewriteService(t, root, "第二版")
	if err := GenerateAPI(force); err != nil {
		t.Fatalf("再次 Force 覆盖应成功，实际: %v", err)
	}
	subs := backupSubdirs(t, root)
	if len(subs) != 2 {
		t.Fatalf("再次 Force 覆盖后备份子目录应为 2 个，实际: %v", subs)
	}
	backups := map[string]bool{}
	for _, sub := range subs {
		backups[readBackup(t, root, sub, serviceFileRel)] = true
	}
	if !backups[firstHandWritten] || !backups[secondHandWritten] {
		t.Errorf("两次覆盖前的内容应各有一份备份，实际备份目录: %v", subs)
	}
}

// TestForceBackupUnderDotMooth Force 覆盖的备份迁入 .mooth/gen-backup/<时间戳>/：
// 备份保持 <原相对路径> 镜像布局、备份根自带 .gitignore；仓根不再散落
// .mooth-gen-backup（旧落点退役）。
func TestForceBackupUnderDotMooth(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	handWritten := rewriteService(t, root, "覆盖前")
	force := genInfo()
	force.Force = true
	if err := GenerateAPI(force); err != nil {
		t.Fatalf("Force 覆盖应成功，实际: %v", err)
	}

	entries, err := os.ReadDir(filepath.Join(root, ".mooth", "gen-backup"))
	if err != nil {
		t.Fatalf("Force 覆盖后 .mooth/gen-backup 应存在: %v", err)
	}
	var stamps []string
	for _, e := range entries {
		if e.IsDir() {
			stamps = append(stamps, e.Name())
		}
	}
	if len(stamps) != 1 {
		t.Fatalf(".mooth/gen-backup 下应恰有一个时间戳子目录，实际: %v", stamps)
	}
	if _, perr := time.Parse(backupTimeLayout, stamps[0]); perr != nil {
		t.Errorf("备份子目录应为时间戳形态（%s），实际 %q: %v", backupTimeLayout, stamps[0], perr)
	}
	// 备份保持 <原相对路径> 镜像布局
	if got := readProjectFile(t, root, filepath.Join(".mooth", "gen-backup", stamps[0], serviceFileRel)); got != handWritten {
		t.Errorf("备份应是覆盖前的手写内容，实际:\n%s", got)
	}
	ignore, err := os.ReadFile(filepath.Join(root, ".mooth", "gen-backup", ".gitignore"))
	if err != nil {
		t.Fatalf(".mooth/gen-backup 应自带 .gitignore: %v", err)
	}
	if string(ignore) != "*" {
		t.Errorf("备份目录 .gitignore 内容应为 *，实际 %q", ignore)
	}
	if _, err := os.Stat(filepath.Join(root, ".mooth-gen-backup")); !os.IsNotExist(err) {
		t.Errorf("仓根不应再散落 .mooth-gen-backup（旧落点退役）: %v", err)
	}
}

// TestGenerateAPIDryRunWritesNothing DryRun 只列清单：不创建任何文件或目录。
func TestGenerateAPIDryRunWritesNothing(t *testing.T) {
	dryRun := func() APIInfo {
		info := genInfo()
		info.DryRun = true
		return info
	}

	t.Run("首次生成前预演", func(t *testing.T) {
		root := setupOverwriteProject(t)
		before := readTree(t, root)
		var out string
		var err error
		out = captureGenStdout(t, func() { err = GenerateAPI(dryRun()) })
		if err != nil {
			t.Fatalf("预演应成功，实际: %v", err)
		}
		if after := readTree(t, root); !reflect.DeepEqual(after, before) {
			t.Errorf("预演不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
		}
		for _, rel := range []string{serviceFileRel, controllerFileRel, routerFileRel} {
			if !strings.Contains(out, rel) {
				t.Errorf("预演应列出将要写入的文件 %s，实际输出:\n%s", rel, out)
			}
		}
	})

	t.Run("有冲突文件时预演", func(t *testing.T) {
		root := setupOverwriteProject(t)
		if err := GenerateAPI(genInfo()); err != nil {
			t.Fatalf("首次生成失败: %v", err)
		}
		handWritten := rewriteService(t, root, "创建逻辑")
		before := readTree(t, root)
		var out string
		var err error
		out = captureGenStdout(t, func() { err = GenerateAPI(dryRun()) })
		if err != nil {
			t.Fatalf("预演应成功，实际: %v", err)
		}
		if after := readTree(t, root); !reflect.DeepEqual(after, before) {
			t.Errorf("预演不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
		}
		if got := readProjectFile(t, root, serviceFileRel); got != handWritten {
			t.Errorf("预演后 service.go 应保持手写内容，实际:\n%s", got)
		}
		if !listedUnder(out, "将会冲突的文件", serviceFileRel) {
			t.Errorf("预演应把 service.go 列入将会冲突的文件，实际输出:\n%s", out)
		}
		if listedUnder(out, "将要写入的文件", serviceFileRel) {
			t.Errorf("预演不应把已存在的 service.go 列入将要写入的文件，实际输出:\n%s", out)
		}
	})
}

// TestGenerateAPIConfirmOverwritePerFile 逐文件确认：同意的文件备份后覆盖，不同意的
// 保持原样并让命令以错误结束；全部同意时正常完成，同样先备份。
func TestGenerateAPIConfirmOverwritePerFile(t *testing.T) {
	// prepare 生成后改写 service.go 与 router.go；返回项目根与三个参照内容。
	prepare := func(t *testing.T) (root, serviceGenerated, serviceHandWritten, routerHandWritten string) {
		t.Helper()
		root = setupOverwriteProject(t)
		if err := GenerateAPI(genInfo()); err != nil {
			t.Fatalf("首次生成失败: %v", err)
		}
		serviceGenerated = readProjectFile(t, root, serviceFileRel)
		serviceHandWritten = rewriteService(t, root, "服务")
		routerHandWritten = rewriteRouter(t, root, "路由")
		return root, serviceGenerated, serviceHandWritten, routerHandWritten
	}

	t.Run("部分同意", func(t *testing.T) {
		root, serviceGenerated, serviceHandWritten, routerHandWritten := prepare(t)
		info := genInfo()
		var asked []string
		info.ConfirmOverwrite = func(rel string) (bool, error) {
			asked = append(asked, rel)
			return rel == serviceFileRel, nil
		}
		err := GenerateAPI(info)
		if err == nil {
			t.Fatal("有文件未确认覆盖时命令应以错误结束")
		}
		if !strings.Contains(err.Error(), routerFileRel) || strings.Contains(err.Error(), serviceFileRel) {
			t.Errorf("错误应只列出未确认覆盖的文件 %s，实际: %v", routerFileRel, err)
		}
		if len(asked) != 2 || !containsPath(asked, serviceFileRel) || !containsPath(asked, routerFileRel) {
			t.Errorf("应逐个询问内容不同的文件，实际询问: %v", asked)
		}
		if got := readProjectFile(t, root, routerFileRel); got != routerHandWritten {
			t.Errorf("未确认覆盖的文件应保持原样，实际:\n%s", got)
		}
		subs := backupSubdirs(t, root)
		if len(subs) != 1 {
			t.Fatalf("同意覆盖的文件应先备份，备份子目录应恰有一个，实际: %v", subs)
		}
		if got := readBackup(t, root, subs[0], serviceFileRel); got != serviceHandWritten {
			t.Errorf("同意覆盖的文件覆盖前应备份，备份内容:\n%s", got)
		}
		if got := readProjectFile(t, root, serviceFileRel); got != serviceGenerated {
			t.Errorf("同意覆盖的文件应改写为生成结果，实际:\n%s", got)
		}
		if _, statErr := os.Stat(filepath.Join(root, backupRootDir, subs[0], routerFileRel)); statErr == nil {
			t.Errorf("未确认覆盖的文件不应出现在备份里")
		}
	})

	t.Run("全部同意", func(t *testing.T) {
		root, _, serviceHandWritten, routerHandWritten := prepare(t)
		info := genInfo()
		info.ConfirmOverwrite = func(string) (bool, error) { return true, nil }
		if err := GenerateAPI(info); err != nil {
			t.Fatalf("全部同意覆盖时应成功，实际: %v", err)
		}
		subs := backupSubdirs(t, root)
		if len(subs) != 1 {
			t.Fatalf("备份子目录应恰有一个，实际: %v", subs)
		}
		if got := readBackup(t, root, subs[0], serviceFileRel); got != serviceHandWritten {
			t.Errorf("service.go 覆盖前应备份，备份内容:\n%s", got)
		}
		if got := readBackup(t, root, subs[0], routerFileRel); got != routerHandWritten {
			t.Errorf("router.go 覆盖前应备份，备份内容:\n%s", got)
		}
	})
}

// TestGenerateAPIConfirmAllDeclinedWritesNothing 逐文件确认全部不同意：与其它
// 拒绝路径一样零写盘——尚未生成的域文件不创建，错误码、词条与面壳挂载三项
// 联动也不执行，整棵目录树保持原样。
func TestGenerateAPIConfirmAllDeclinedWritesNothing(t *testing.T) {
	root := setupOverwriteProject(t)
	// 域目录里只有一份手写的 controller.go（与生成结果不同），其余域文件尚未生成
	handWritten := "package product\n\n// 手写控制器，与生成结果不同\n"
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(controllerFileRel)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, controllerFileRel, handWritten)
	before := readTree(t, root)
	// 联动目标已在盘上（正式生成时会改写它们），待生成的域文件尚不存在
	for _, rel := range []string{
		filepath.Join("modules", "order", "internal", "ecode", "ecode.go"),
		filepath.Join("modules", "order", "userapi", "main.go"),
	} {
		if _, ok := before[rel]; !ok {
			t.Fatalf("fixture 前置失败：联动目标应已在盘上 %s", rel)
		}
	}
	if _, ok := before[serviceFileRel]; ok {
		t.Fatalf("fixture 前置失败：service.go 尚未生成，不应在盘上")
	}

	info := genInfo()
	var asked []string
	info.ConfirmOverwrite = func(rel string) (bool, error) {
		asked = append(asked, rel)
		return false, nil
	}
	err := GenerateAPI(info)
	if err == nil {
		t.Fatal("全部拒绝覆盖时应以错误结束")
	}
	if !strings.Contains(err.Error(), controllerFileRel) {
		t.Errorf("错误应列出未确认覆盖的文件，实际: %v", err)
	}
	if !containsPath(asked, controllerFileRel) {
		t.Errorf("应询问手写的 controller.go，实际询问: %v", asked)
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("全部拒绝时不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}
}

// TestGenerateAPIConfirmAbortStopsEverything 逐文件确认被用户中止（如 Ctrl+C）：
// 生成立即结束、不再询问后续文件，此前同意的文件也不写盘（与缺参询问的立即
// 退出一致）——确认阶段先于备份与写入，中止发生在任何写盘之前。
func TestGenerateAPIConfirmAbortStopsEverything(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	handWritten := rewriteService(t, root, "服务")
	rewriteRouter(t, root, "路由")
	before := readTree(t, root)

	info := genInfo()
	var asked []string
	abortErr := errors.New("user aborted")
	info.ConfirmOverwrite = func(rel string) (bool, error) {
		asked = append(asked, rel)
		if rel == serviceFileRel {
			return true, nil // 第一个文件同意，其后中止
		}
		return false, abortErr
	}
	err := GenerateAPI(info)
	if !errors.Is(err, abortErr) {
		t.Fatalf("中止错误应向上传播，实际: %v", err)
	}
	if len(asked) != 2 {
		t.Errorf("中止后不再询问后续文件，实际询问: %v", asked)
	}
	if got := readProjectFile(t, root, serviceFileRel); got != handWritten {
		t.Errorf("中止后此前同意的文件也不写盘，service.go 应保持手写内容:\n%s", got)
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("中止时不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}
}

// TestGenerateAPIDryRunPublicHint 预演不执行面壳挂载联动，--public 是否生效
// 无从谈起：预演输出写明挂载联动不执行与 --public 届时的生效规则，避免
// 使用者把预演输出当挂载结论。
func TestGenerateAPIDryRunPublicHint(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	before := readTree(t, root)
	pub := genInfo()
	pub.Public = true
	pub.DryRun = true
	var err error
	out := captureGenStdout(t, func() { err = GenerateAPI(pub) })
	if err != nil {
		t.Fatalf("预演应成功，实际: %v", err)
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("预演不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}
	if !strings.Contains(out, "--public") || !strings.Contains(out, "未生效") {
		t.Errorf("预演输出应写明挂载联动不执行与 --public 的生效规则，实际输出:\n%s", out)
	}
}

// TestGenerateAPIEndpointShrinkRefused 换参数重跑使端点集合缩小：路由等文件与生成
// 结果不同，默认拒绝而不是静默缩小；确认覆盖后按新的端点集合重写。
func TestGenerateAPIEndpointShrinkRefused(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	routerBefore := readProjectFile(t, root, routerFileRel)
	if !strings.Contains(routerBefore, `ra.GET("/:id", api.Detail)`) {
		t.Fatalf("fixture 前置失败：首次生成的 router.go 应含详情路由（测试自身缺陷）:\n%s", routerBefore)
	}

	shrink := genInfo()
	delete(shrink.Endpoints, "detail")
	err := GenerateAPI(shrink)
	if err == nil {
		t.Fatal("端点集合缩小的重跑默认应拒绝")
	}
	for _, rel := range []string{routerFileRel, controllerFileRel, serviceFileRel} {
		if !strings.Contains(err.Error(), rel) {
			t.Errorf("错误应列出内容不同的文件 %s，实际: %v", rel, err)
		}
	}
	if got := readProjectFile(t, root, routerFileRel); got != routerBefore {
		t.Errorf("被拒绝时路由文件不应缩小，实际:\n%s", got)
	}

	shrink.Force = true
	if err := GenerateAPI(shrink); err != nil {
		t.Fatalf("确认覆盖后应成功，实际: %v", err)
	}
	if got := readProjectFile(t, root, routerFileRel); strings.Contains(got, `api.Detail`) {
		t.Errorf("确认覆盖后路由应按新的端点集合重写，实际:\n%s", got)
	}
}

// TestMountPublicReportedIneffectiveWhenMounted 域已挂载后带 --public 重跑：
// 挂载保持不变，输出写明 --public 未生效。
func TestMountPublicReportedIneffectiveWhenMounted(t *testing.T) {
	root := setupOverwriteProject(t)
	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	shellRel := filepath.Join("modules", "order", "userapi", "main.go")
	shellBefore := readProjectFile(t, root, shellRel)

	pub := genInfo()
	pub.Public = true
	var err error
	out := captureGenStdout(t, func() { err = GenerateAPI(pub) })
	if err != nil {
		t.Fatalf("已挂载域的重跑应成功，实际: %v", err)
	}
	if !strings.Contains(out, "--public") || !strings.Contains(out, "未生效") {
		t.Errorf("输出应写明 --public 未生效，实际输出:\n%s", out)
	}
	if got := readProjectFile(t, root, shellRel); got != shellBefore {
		t.Errorf("已挂载的面壳不应改动，实际:\n%s", got)
	}
}

// TestPlanFilesReportsExistingState PlanFiles 零写盘地给出每个目标文件的存在性与
// 内容差异。
func TestPlanFilesReportsExistingState(t *testing.T) {
	root := setupOverwriteProject(t)
	before := readTree(t, root)
	plans, err := PlanFiles(genInfo())
	if err != nil {
		t.Fatalf("PlanFiles 失败: %v", err)
	}
	if len(plans) != 5 {
		t.Fatalf("域目标文件应 5 个，实际 %d", len(plans))
	}
	for _, p := range plans {
		if p.Exists || p.Diverged {
			t.Errorf("尚未生成时 %s 不应标记为已存在或有差异", p.Path)
		}
		if p.Content == "" {
			t.Errorf("%s 的生成内容不应为空", p.Path)
		}
	}
	if after := readTree(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("PlanFiles 不得写盘，目录树前后不一致:\n--- 前 ---\n%v\n--- 后 ---\n%v", keys(before), keys(after))
	}

	if err := GenerateAPI(genInfo()); err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	plans, err = PlanFiles(genInfo())
	if err != nil {
		t.Fatalf("生成后 PlanFiles 失败: %v", err)
	}
	for _, p := range plans {
		if !p.Exists || p.Diverged {
			t.Errorf("生成后重查 %s 应为已存在且内容相同", p.Path)
		}
	}

	rewriteService(t, root, "创建逻辑")
	plans, err = PlanFiles(genInfo())
	if err != nil {
		t.Fatalf("改写后 PlanFiles 失败: %v", err)
	}
	for _, p := range plans {
		wantDiverged := p.Path == serviceFileRel
		if !p.Exists || p.Diverged != wantDiverged {
			t.Errorf("%s 应为已存在且差异=%v，实际存在=%v 差异=%v", p.Path, wantDiverged, p.Exists, p.Diverged)
		}
	}
}

// TestReserveBackupDirKeepsEarlierBackup 同一秒内再次覆盖：时间戳目录已存在时改用
// 追加序号的目录，先前的备份不被后一次覆盖。
func TestReserveBackupDirKeepsEarlierBackup(t *testing.T) {
	base := t.TempDir()
	stamp := "20261209-153000"
	first, err := reserveBackupDir(base, stamp)
	if err != nil {
		t.Fatalf("创建备份目录失败: %v", err)
	}
	if want := filepath.Join(base, stamp); first != want {
		t.Fatalf("首个备份目录应为 %s，实际 %s", want, first)
	}
	for i, want := range []string{stamp + "-2", stamp + "-3"} {
		got, err := reserveBackupDir(base, stamp)
		if err != nil {
			t.Fatalf("创建备份目录失败: %v", err)
		}
		if got != filepath.Join(base, want) {
			t.Errorf("第 %d 次同名备份目录应为 %s，实际 %s", i+2, want, got)
		}
	}
}

// listedUnder 输出中 path 是否列在 heading 之下的清单里（清单项以「  - 」起行）。
func listedUnder(out, heading, path string) bool {
	idx := strings.Index(out, heading)
	if idx < 0 {
		return false
	}
	lines := strings.Split(out[idx:], "\n")
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "  - ") {
			break
		}
		if strings.Contains(line, path) {
			return true
		}
	}
	return false
}

// containsPath 路径清单是否含指定路径。
func containsPath(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

// keys 目录树快照的条目名（失败信息用）。
func keys(tree map[string]string) []string {
	out := make([]string, 0, len(tree))
	for k := range tree {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
