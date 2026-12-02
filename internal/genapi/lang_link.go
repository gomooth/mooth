package genapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// langsZhCNMsg / langsOtherMsg 域 NotFound 词条文案（zh-* 前缀语言
// 中文文案，其余语言英文——零配置覆盖现状语言集合，新语言文件出现即自动登记）。
const (
	langsZhCNMsg  = "记录不存在"
	langsOtherMsg = "record not found"
	langsEOFTail  = "\n" // 序列化产物末尾换行（与模块 langs 现产物字节形态一致）
)

// insertLangEntries gen-api ecode 联动之词条侧：向模块
// modules/<m>/langs/*.json 插入码 <code> 的词条（glob 驱动——有几个语言文件
// 写几个）。
//
// 幂等：键已存在跳过该文件（不覆盖手写文案）。归一：读经 Unmarshal、写按键
// 字典序 + 2 空格缩进 + 末尾换行（手写乱序形态归一到约定，语义不丢）。
// langs 目录缺失或无 json 文件（无码模块首跑 gen-api）时连带创建三语言骨架
// （zh-CN/en-US/zh-HK，语言集合与模板仓现状同源）。
func insertLangEntries(projectRoot, module string, code int) error {
	langsDir := filepath.Join(projectRoot, "modules", module, "langs")
	if _, err := os.Stat(langsDir); err != nil {
		// 目录缺失：连带创建三语言骨架后继续走插入循环
		if err := scaffoldLangFiles(projectRoot, langsDir, code); err != nil {
			return err
		}
	}

	files, err := filepath.Glob(filepath.Join(langsDir, "*.json"))
	if err != nil {
		return fmt.Errorf("扫描 %s 失败: %w", langsDir, err)
	}
	if len(files) == 0 {
		// 空目录（手删过语言文件）与目录缺失同构：连带创建后重扫
		if err := scaffoldLangFiles(projectRoot, langsDir, code); err != nil {
			return err
		}
		if files, err = filepath.Glob(filepath.Join(langsDir, "*.json")); err != nil || len(files) == 0 {
			return fmt.Errorf("模块 %s 的 langs 目录创建后仍无 json 语言文件（%s），无法联动词条", module, langsDir)
		}
	}

	key := strconv.Itoa(code)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("读取 %s 失败: %w", file, err)
		}
		entries := map[string]string{}
		if err := json.Unmarshal(data, &entries); err != nil {
			return fmt.Errorf("解析 %s 失败（应为 {\"<码>\": \"<文案>\"} 的 json 对象）: %w", file, err)
		}
		if _, exists := entries[key]; exists {
			fmt.Printf("词条 %s 已存在于 %s，跳过（不覆盖手写文案）\n", key, relativePath(file))
			continue
		}

		lang := strings.TrimSuffix(filepath.Base(file), ".json")
		msg := langsOtherMsg
		if strings.HasPrefix(lang, "zh-") || lang == "zh" {
			msg = langsZhCNMsg
		}
		entries[key] = msg

		out, err := marshalLangEntries(entries)
		if err != nil {
			return fmt.Errorf("序列化 %s 失败: %w", file, err)
		}
		if err := os.WriteFile(file, out, 0o644); err != nil {
			return fmt.Errorf("写入 %s 失败: %w", file, err)
		}
		fmt.Printf("词条 %s 已插入 %s\n", key, relativePath(file))
	}
	return nil
}

// scaffoldLangFiles langs 缺失时连带创建语言骨架文件（各含单词条 <code>）：
// 语言集合从仓现状推导（langScaffoldSet）；zh 系中文文案、en 英文文案；
// 序列化口径与插入路径一致（字典序+2 空格缩进+末尾换行——首词条即唯一键）。
// 幂等：文件已存在跳过（不覆盖）。
func scaffoldLangFiles(projectRoot, langsDir string, code int) error {
	if err := os.MkdirAll(langsDir, 0o755); err != nil {
		return fmt.Errorf("创建 %s 失败: %w", langsDir, err)
	}
	key := strconv.Itoa(code)
	for _, lang := range langScaffoldSet(projectRoot) {
		path := filepath.Join(langsDir, lang+".json")
		if _, err := os.Stat(path); err == nil {
			continue // 已存在不覆盖（幂等）
		}
		msg := langsOtherMsg
		if strings.HasPrefix(lang, "zh-") || lang == "zh" {
			msg = langsZhCNMsg
		}
		out, err := marshalLangEntries(map[string]string{key: msg})
		if err != nil {
			return fmt.Errorf("序列化 %s 失败: %w", path, err)
		}
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return fmt.Errorf("写入 %s 失败: %w", path, err)
		}
		fmt.Printf("词条骨架已连带创建 %s\n", relativePath(path))
	}
	return nil
}

// langScaffoldSet 词条骨架的语言集合：以 shared/lang/langs/*.json 为机制级
// 权威（「支持的语言标识以这两处实际文件为准」——仓内扩语言时无码模块的
// 骨架跟齐，缺语言=该语言下词条静默回退内置文案）；shared 不可达或为空时
// fallback 三语言（与模板仓现状语言集合同源）。
func langScaffoldSet(projectRoot string) []string {
	files, err := filepath.Glob(filepath.Join(projectRoot, "shared", "lang", "langs", "*.json"))
	if err != nil || len(files) == 0 {
		return []string{"zh-CN", "en-US", "zh-HK"}
	}
	langs := make([]string, 0, len(files))
	for _, f := range files {
		langs = append(langs, strings.TrimSuffix(filepath.Base(f), ".json"))
	}
	sort.Strings(langs)
	return langs
}

// marshalLangEntries 按键字典序序列化为 2 空格缩进 + 末尾换行的 json 对象。
// 不依赖 encoding/json 的 map 输出序（实现细节），显式有序键逐条拼接。
func marshalLangEntries(entries map[string]string) ([]byte, error) {
	var buf strings.Builder
	buf.WriteString("{\n")
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(entries[k])
		if err != nil {
			return nil, err
		}
		buf.WriteString("  ")
		buf.Write(kb)
		buf.WriteString(": ")
		buf.Write(vb)
		if i < len(keys)-1 {
			buf.WriteString(",")
		}
		buf.WriteString("\n")
	}
	buf.WriteString("}")
	buf.WriteString(langsEOFTail)
	return []byte(buf.String()), nil
}
