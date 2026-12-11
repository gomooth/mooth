package addmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// BaselineFile 模块根下的安装态基线文件（与市场侧声明标记分离：
// 声明归市场、基线归安装器）。结构化元数据带格式后缀（家族命名规则）。
const BaselineFile = ".mooth-install.toml"

// BaselineSnapshotFormat 基线快照格式版本。3 = 新增取版 ref；2 = 模型快照键
// 改结构体名（与文件拆分无关），并新增枚举取值/错误码/路由路径三类扩展快照；
// 更早版本无 format 键（旧格式读入时视为 1，升级成功后按新格式写回）。
const BaselineSnapshotFormat = 3

// Baseline 装时基线——升级链的判脏与破坏闸对拍基准。
type Baseline struct {
	Version     string              `toml:"version"`      // tag、源 commit sha、或 "local:<路径>"（无升级基线形态）
	Ref         string              `toml:"ref"`          // 取版 ref（tag/分支名；空 = 旧格式基线或非 ref 取版形态）
	Source      string              `toml:"source"`       // 实际源（remote 优先于缓存路径）
	InstalledAt string              `toml:"installed_at"` // RFC3339
	Files       map[string]string   `toml:"files"`        // 模块内斜杠相对路径 → sha256 hex
	Format      int                 `toml:"format"`       // 快照格式版本（BaselineSnapshotFormat）
	Models      ModelSnapshot       `toml:"models"`       // 模型字段集快照：结构体名 → 字段集（破坏闸基线）
	Enums       map[string][]string `toml:"enums"`        // 枚举类型 → 取值名（声明顺序）
	Codes       map[string]string   `toml:"codes"`        // 错误码常量名 → 数值文本
	Routes      []string            `toml:"routes"`       // 路由路径（排序去重）
}

// legacyBaseline 旧格式基线（快照格式 1：模型按「文件路径 → 结构体 → 字段」
// 嵌套存放，无 format/enums/codes/routes 键）——只用于读入摊平。
type legacyBaseline struct {
	Version     string                              `toml:"version"`
	Source      string                              `toml:"source"`
	InstalledAt string                              `toml:"installed_at"`
	Files       map[string]string                   `toml:"files"`
	Models      map[string]map[string][]StructField `toml:"models"`
}

// LoadBaseline 读模块基线；无文件返回 (nil, nil)——存量安装形态，升级链
// 据此给「remove+add 重装获得基线」指引。严格未知键：文件含结构体未声明
// 的键即报错（基线字段拼错不能静默丢弃）。旧格式快照读入时按结构体名
// 摊平、Format 记为 1（升级成功后由安装器按新格式写回）。
func LoadBaseline(moduleRoot string) (*Baseline, error) {
	data, err := os.ReadFile(filepath.Join(moduleRoot, BaselineFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读基线文件失败: %w", err)
	}
	var b Baseline
	md, derr := toml.Decode(string(data), &b)
	if derr != nil {
		// 新格式解码失败的最常见原因是旧格式快照（模型键是文件路径的嵌套
		// 表）——按旧结构再解码摊平；同样失败才是真损坏
		var legacy legacyBaseline
		lmd, lerr := toml.Decode(string(data), &legacy)
		if lerr != nil {
			return nil, fmt.Errorf("基线文件损坏（%s）: %v——remove-module 后 add-module 重装获得基线", BaselineFile, derr)
		}
		if undecoded := lmd.Undecoded(); len(undecoded) > 0 {
			return nil, fmt.Errorf("基线文件（%s）含未知键 %v——remove-module 后 add-module 重装获得基线", BaselineFile, undecoded)
		}
		return &Baseline{
			Version:     legacy.Version,
			Source:      legacy.Source,
			InstalledAt: legacy.InstalledAt,
			Files:       legacy.Files,
			Format:      1,
			Models:      flattenLegacyModels(legacy.Models),
		}, nil
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("基线文件（%s）含未知键 %v——remove-module 后 add-module 重装获得基线", BaselineFile, undecoded)
	}
	if b.Format == 0 {
		// 快照格式键未写 = 旧版 mooth 写出的基线（旧格式语义），按 1 读
		b.Format = 1
	}
	if b.Format > BaselineSnapshotFormat {
		return nil, fmt.Errorf("基线快照格式 %d 高于本 mooth 支持的 %d：请升级 mooth（go install github.com/gomooth/mooth@latest）后再升级该模块", b.Format, BaselineSnapshotFormat)
	}
	return &b, nil
}

// RefOrVersion 取版依据：ref 非空取 ref（精确取版形态），否则回退 Version
// （旧格式基线无 ref 键，或 sha/local 形态）。
func (b *Baseline) RefOrVersion() string {
	if b.Ref != "" {
		return b.Ref
	}
	return b.Version
}

// IsLocalBaseline 无升级基线形态判定：Version 以 "local:" 开头（非 git 本地
// 目录源装出，升级链拒绝）。
func IsLocalBaseline(b *Baseline) bool {
	return strings.HasPrefix(b.Version, "local:")
}

// flattenLegacyModels 旧格式模型快照（文件路径 → 结构体名 → 字段集）摊平为
// 结构体名 → 字段集；同名结构体跨文件出现时按文件路径序后者为准（旧版
// 快照本就允许此形态，摊平保证确定性）。
func flattenLegacyModels(legacy map[string]map[string][]StructField) ModelSnapshot {
	flat := ModelSnapshot{}
	for _, file := range sortedLegacyFiles(legacy) {
		for name, fields := range legacy[file] {
			flat[name] = fields
		}
	}
	return flat
}

// sortedLegacyFiles 旧格式快照的文件键升序（摊平覆盖顺序确定性用）。
func sortedLegacyFiles(legacy map[string]map[string][]StructField) []string {
	keys := make([]string, 0, len(legacy))
	for k := range legacy {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TreeHashes 模块树逐文件 sha256（斜杠相对键；跳过模块根下的基线文件自身）。
func TreeHashes(moduleRoot string) (map[string]string, error) {
	hashes := map[string]string{}
	err := filepath.Walk(moduleRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(moduleRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == BaselineFile {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hashes[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("遍历模块树失败: %w", err)
	}
	return hashes, nil
}

// stampBaseline Install 装时戳记：以装时源树为基准（与落盘内容一致）。
// version 取值序：opts.Version（tag 形态）→ 源 git HEAD sha（clone 形态）→
// "local:<srcDir>"（非 git 本地源——无升级基线形态，升级链拒绝）。
// source 取值序：opts.Remote 非空优先——唯一双设形态是升级链传「已解析源
// 路径 + 远端地址」，此规则使戳记远端地址而非缓存路径；否则已解析本地源。
func stampBaseline(opts Options, srcDir, srcModuleRoot, dstModuleRoot string) error {
	version := opts.Version
	if version == "" {
		if sha := gitHeadSha(srcDir); sha != "" {
			version = sha
		} else {
			version = "local:" + srcDir
		}
	}
	source := opts.Remote
	if source == "" {
		source = srcDir
	}
	files, err := TreeHashes(srcModuleRoot)
	if err != nil {
		return err
	}
	models, enums, codes, routes, err := SnapshotModels(srcModuleRoot)
	if err != nil {
		return err
	}
	b := Baseline{
		Version:     version,
		Source:      source,
		InstalledAt: time.Now().Format(time.RFC3339),
		Files:       files,
		Format:      BaselineSnapshotFormat,
		Models:      models,
		Enums:       enums,
		Codes:       codes,
		Routes:      routes,
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(b); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dstModuleRoot, BaselineFile), buf.Bytes(), 0o644)
}

// gitHeadSha 源仓 HEAD sha；非 git 仓或 git 不可用返回空串（调用方落 local 形态）。
func gitHeadSha(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
