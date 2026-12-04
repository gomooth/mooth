package addmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// BaselineFile 模块根下的安装态基线文件（与市场侧声明标记分离：
// 声明归市场、基线归安装器）。结构化元数据带格式后缀（家族命名规则）。
const BaselineFile = ".mooth-install.toml"

// Baseline 装时基线——升级链的判脏与破坏闸对拍基准。
type Baseline struct {
	Version     string            `toml:"version"`      // tag、源 commit sha、或 "local:<路径>"（无升级基线形态）
	Source      string            `toml:"source"`       // 实际源（remote 优先于缓存路径）
	InstalledAt string            `toml:"installed_at"` // RFC3339
	Files       map[string]string `toml:"files"`        // 模块内斜杠相对路径 → sha256 hex
	Models      ModelSnapshot     `toml:"models"`       // 模型字段集快照（破坏闸基线）
}

// LoadBaseline 读模块基线；无文件返回 (nil, nil)——存量安装形态，升级链
// 据此给「remove+add 重装获得基线」指引。严格未知键：文件含结构体未声明
// 的键即报错（基线字段拼错不能静默丢弃）。
func LoadBaseline(moduleRoot string) (*Baseline, error) {
	data, err := os.ReadFile(filepath.Join(moduleRoot, BaselineFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读基线文件失败: %w", err)
	}
	var b Baseline
	md, err := toml.Decode(string(data), &b)
	if err != nil {
		return nil, fmt.Errorf("基线文件损坏（%s）: %v——remove-module 后 add-module 重装获得基线", BaselineFile, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("基线文件（%s）含未知键 %v——remove-module 后 add-module 重装获得基线", BaselineFile, undecoded)
	}
	return &b, nil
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
	models, err := SnapshotModels(srcModuleRoot)
	if err != nil {
		return err
	}
	b := Baseline{
		Version:     version,
		Source:      source,
		InstalledAt: time.Now().Format(time.RFC3339),
		Files:       files,
		Models:      models,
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
