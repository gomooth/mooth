package engineenable

import (
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// 锚点（跨仓契约，A2 定）——与 qst engines.go 现行锚文本逐字；消费锚在首个
// init 的 redis 消费块后、生产锚在次 init 的 redis 生产块后，新引擎注册块一律
// 插各自锚行之前（块序列向下积累、锚恒为已注册区末行）。
const (
	anchorConsume = "// NOTE: 新消费引擎注册块加在此处之前"
	anchorProduce = "// NOTE: 新生产引擎注册块加在此处之前"
)

// IsEnabled 引擎是否已在 engines.go 接线：消费与生产两类注册（RegisterEngine/
// RegisterProducer 的 "<engine>" 行级子串）均在。行级判断跳过注释行（I1 先例：
// 全文子串会被注释文本误命中）；半接线（只含其一）按未启用计——Enable 插块时
// 会明确报错不重复。空引擎恒为未接线。
func IsEnabled(enginesSrc, engine string) bool {
	if engine == "" {
		return false
	}
	return containsLineMark(enginesSrc, `mqhelper.RegisterEngine("`+engine+`"`) &&
		containsLineMark(enginesSrc, `mqhelper.RegisterProducer("`+engine+`"`)
}

// containsLineMark 行级子串：某非注释行含 mark 即真。
func containsLineMark(src, mark string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		if strings.Contains(line, mark) {
			return true
		}
	}
	return false
}

// InsertEngineBlocks 在 engines.go 源文本插引擎注册块（纯函数，落盘归 Enable）：
// 消费块插消费锚前、生产块插生产锚前，import 行按 gomooth/mq 家族路径序落位。
// 锚缺失报错（模板非 V2 或被手改——连带启用依赖锚点插入）；已含该引擎注册报错
// （明确不重复）；结果经 gofmt（format.Source）校验并规范化后返回（语法破坏不返回）。
func InsertEngineBlocks(src, engine string) (string, error) {
	if _, ok := Drivers[engine]; !ok {
		return "", fmt.Errorf("引擎 %q 无注册块（可连带启用: kafka, httpsqs, rabbitmq；redis 为缺省已接线）", engine)
	}
	if containsLineMark(src, `mqhelper.RegisterEngine("`+engine+`"`) {
		return "", fmt.Errorf("engines.go 已含 %s 消费注册块（不重复插入；如需调整请手工编辑）", engine)
	}
	if containsLineMark(src, `mqhelper.RegisterProducer("`+engine+`"`) {
		return "", fmt.Errorf("engines.go 已含 %s 生产注册块（不重复插入；如需调整请手工编辑）", engine)
	}

	var err error
	src, err = insertBeforeAnchorLine(src, consumeBlocks[engine], anchorConsume)
	if err != nil {
		return "", err
	}
	src, err = insertBeforeAnchorLine(src, produceBlocks[engine], anchorProduce)
	if err != nil {
		return "", err
	}
	src, err = insertEngineImport(src, engine)
	if err != nil {
		return "", err
	}

	formatted, err := format.Source([]byte(src))
	if err != nil {
		return "", fmt.Errorf("插 %s 注册块后 engines.go 语法非法（拒绝返回）: %w\n--- 改写后 ---\n%s", engine, err, src)
	}
	return string(formatted), nil
}

// insertBeforeAnchorLine 锚行前插入块（行级 trimmed 前缀匹配锚——I1 先例：全文
// 子串会被含锚文本的行误命中；锚缺失即报错）。块与锚行间留一空行、锚前既有空行
// 保留——插入序向下积累，锚恒为已注册区末行（gofmt 稳定）。
func insertBeforeAnchorLine(src, block, anchor string) (string, error) {
	lines := strings.Split(src, "\n")
	idx := anchorLineIndex(lines, anchor)
	if idx < 0 {
		return "", fmt.Errorf("engines.go 无锚点 %q（模板非 V2 或被手改；连带启用依赖锚点插入，请恢复模板锚点或手工接线）", anchor)
	}
	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines)+1)
	out = append(out, lines[:idx]...)
	out = append(out, blockLines...)
	out = append(out, "")
	out = append(out, lines[idx:]...)
	return strings.Join(out, "\n"), nil
}

// anchorLineIndex 首个行级 trimmed 前缀匹配锚的行号（无匹配返回 -1；前缀匹配
// 兼容锚行尾注，注释化的锚不以锚文本开头不误命中）。
func anchorLineIndex(lines []string, anchor string) int {
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), anchor) {
			return i
		}
	}
	return -1
}

// insertEngineImport 在 import 块的 gomooth/mq 驱动家族中按 import 路径序插入
// 引擎 import 行（家族序与模板收敛前形态一致）。import 块或家族缺失报错（模板
// 被手改——引导手工补）。
func insertEngineImport(src, engine string) (string, error) {
	imp := engineImports[engine]
	path := Drivers[engine].Pkg
	lines := strings.Split(src, "\n")
	start, end := -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "import (" {
			start = i
			continue
		}
		if start >= 0 && trimmed == ")" {
			end = i
			break
		}
	}
	if start < 0 || end < 0 {
		return "", fmt.Errorf("engines.go 缺 import 块，无法插入 %s import（模板被手改；请手工补）", path)
	}
	insertAt, lastFamily := -1, -1
	for i := start + 1; i < end; i++ {
		p, ok := quotedImportPath(lines[i])
		if !ok || !strings.HasPrefix(p, "github.com/gomooth/mq") {
			continue
		}
		lastFamily = i
		if p > path {
			insertAt = i
			break
		}
	}
	if lastFamily < 0 {
		return "", fmt.Errorf("engines.go import 块无 gomooth/mq 驱动 import（模板被手改；请手工补 %s）", path)
	}
	if insertAt < 0 {
		insertAt = lastFamily + 1
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:insertAt]...)
	out = append(out, imp)
	out = append(out, lines[insertAt:]...)
	return strings.Join(out, "\n"), nil
}

// quotedImportPath 取 import 行引号内的路径（非 import 行/注释行返回 false）。
func quotedImportPath(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "//") {
		return "", false
	}
	first := strings.Index(t, `"`)
	last := strings.LastIndex(t, `"`)
	if first < 0 || last <= first {
		return "", false
	}
	return t[first+1 : last], true
}

// ConfigSections 引擎的 TOML 配置段（[consumer.<engine>] 与 [producer.<engine>]，
// 两段间空行分隔、以换行收尾——可直接作 EOF 追加体）；未知引擎返回空串。文本源
// qst 收敛前 config.example.toml，注释风格对齐（见 drivers.go 段表注释）。
func ConfigSections(engine string) string {
	consume, ok := configConsumeSections[engine]
	if !ok {
		return ""
	}
	return consume + "\n" + configProduceSections[engine]
}

// Enable 在模板仓根连带启用引擎，五步顺序：
//
//	① go get <Pkg>@<Version>（cmd.Dir=repoRoot，stdout/stderr 合并透传进报错；
//	   失败整体报错——②③④未动，模板仓零改动）
//	② 读 engines.go → InsertEngineBlocks（gofmt 校验）→ 写回（插块失败 engines.go
//	   不落盘；此时 go.mod 已加依赖，报错注明可手工接线或回退）
//	③ go mod tidy（失败不回滚——②已写入且语法已校验，报错提示手工 tidy 排查）
//	④ 配置段追加 storage/config/{config.example.toml,config.toml}（存在才动，
//	   EOF 追加；段已存在跳过——幂等）
//	⑤ 打印提醒：[consumer].engine / [producer].engine 为部署决策需自行切换
//
// engines.go 路径不存在报错「非模板仓根（cwd 须为 qst 根）」——先于 ①，避免在
// 错误目录执行 go get。引擎先行、模块文件后写：本函数失败即中止，调用方（四命令
// wiring）模块侧未动。
func Enable(repoRoot, engine string) error {
	drv, ok := Drivers[engine]
	if !ok {
		return fmt.Errorf("引擎 %q 无连带启用（可启用: kafka, httpsqs, rabbitmq；redis 为缺省已接线）", engine)
	}
	enginesPath := filepath.Join(repoRoot, EnginesRelPath)
	if _, err := os.Stat(enginesPath); err != nil {
		return fmt.Errorf("非模板仓根（cwd 须为 qst 根）：找不到 %s", EnginesRelPath)
	}

	// ① 依赖拉取（失败整体报错，后续步骤未动）
	if err := runGo(repoRoot, "get", drv.Pkg+"@"+drv.Version); err != nil {
		return fmt.Errorf("go get %s@%s 失败（模板仓未做任何改动）: %w", drv.Pkg, drv.Version, err)
	}

	// ② 注册块插回（gofmt 校验过才落盘）
	src, err := os.ReadFile(enginesPath)
	if err != nil {
		return fmt.Errorf("读 %s 失败: %w", EnginesRelPath, err)
	}
	out, err := InsertEngineBlocks(string(src), engine)
	if err != nil {
		return fmt.Errorf("engines.go 插 %s 注册块失败（go.mod 已加依赖、engines.go 未动；可手工接线或回退 go.mod）: %w", engine, err)
	}
	if err := os.WriteFile(enginesPath, []byte(out), 0o644); err != nil {
		return fmt.Errorf("写 %s 失败: %w", EnginesRelPath, err)
	}

	// ③ tidy（失败不回滚——②已校验语法，提示手工 tidy）
	if err := runGo(repoRoot, "mod", "tidy"); err != nil {
		return fmt.Errorf("go mod tidy 失败（engines.go 已写入且语法已校验，请手工执行 go mod tidy 排查）: %w", err)
	}

	// ④ 配置段追加（存在才动、段已存在跳过）
	if err := appendConfigSections(repoRoot, engine); err != nil {
		return err
	}

	// ⑤ 部署决策提醒（引擎接线 ≠ 切引擎——[consumer].engine/[producer].engine 归部署）
	fmt.Println("ℹ️  [consumer].engine / [producer].engine 为部署决策需自行切换（mooth 只接线引擎，不替你切引擎）")
	return nil
}

// runGo 在 repoRoot 执行 go 子命令（stdout/stderr 合并透传进报错）。
func runGo(repoRoot string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// appendConfigSections 配置段追加（Enable ④）：两配置文件存在才动，EOF 追加
// 引擎段——consumer/producer 段各自「已存在跳过」（幂等，半存在只补缺段）；
// 既有内容与追加段间归一为单空行分隔（尾随多余换行收敛、缺换行补齐）。
func appendConfigSections(repoRoot, engine string) error {
	consume, okC := configConsumeSections[engine]
	produce, okP := configProduceSections[engine]
	if !okC || !okP {
		return fmt.Errorf("引擎 %q 无配置段（可连带启用: kafka, httpsqs, rabbitmq）", engine)
	}
	for _, name := range []string{"config.example.toml", "config.toml"} {
		path := filepath.Join(repoRoot, "storage", "config", name)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue // 存在才动
		}
		if err != nil {
			return fmt.Errorf("读 %s 失败: %w", path, err)
		}
		content := string(data)
		var appendix string
		if !hasTomlSection(content, "[consumer."+engine+"]") {
			appendix += consume
		}
		if !hasTomlSection(content, "[producer."+engine+"]") {
			if appendix != "" {
				appendix += "\n"
			}
			appendix += produce
		}
		if appendix == "" {
			continue // 两段齐备，零写入
		}
		out := strings.TrimRight(content, "\n") + "\n\n" + appendix
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			return fmt.Errorf("写 %s 失败: %w", path, err)
		}
	}
	return nil
}

// hasTomlSection TOML 段头行级判断（trimmed 相等——防注释/值文本误命中）。
func hasTomlSection(content, header string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == header {
			return true
		}
	}
	return false
}
