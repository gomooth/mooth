// Package moothpaths 仓库根 .mooth/ 目录的布局常量与迁移助手：
// 仓根散落的 mooth 自留文件（origin/layout/engines/备份目录/市场索引等）
// 统一收拢进 .mooth/，并保留对仓根旧路径的双读回退——读取向新优先、
// 旧路径兜底；迁移搬运与旧路径清理也在此收口。
// 路径一律为仓根相对、斜杠分隔的相对路径，包内以 filepath.Join(root, …) 落盘。
// 本包为叶子包，只依赖标准库。
package moothpaths

import (
	"os"
	"path/filepath"
)

// .mooth/ 目录及其下布局与仓根旧落点。
const (
	// Dir 仓库根下 mooth 自留目录名。
	Dir = ".mooth"

	// OriginFile 模板仓来源记录（仓根相对路径）。
	OriginFile = Dir + "/origin"
	// LegacyOriginFile 旧落点：仓根 .mooth-origin。
	LegacyOriginFile = ".mooth-origin"

	// LayoutFile 模板布局基线记录。
	LayoutFile = Dir + "/layout"
	// LegacyLayoutFile 旧落点：仓根 .mooth-layout。
	LegacyLayoutFile = ".mooth-layout"

	// EnginesFile 引擎接线声明。
	EnginesFile = Dir + "/engines.toml"
	// LegacyEnginesFile 旧落点：仓根 .mooth-engines.toml。
	LegacyEnginesFile = ".mooth-engines.toml"

	// UpgradeDir 升级过程产物目录。
	UpgradeDir = Dir + "/upgrade"

	// BackupDir 升级备份目录（整树备份）。
	BackupDir = UpgradeDir + "/backup"
	// LegacyBackupDir 旧落点：仓根 .mooth-upgrade-backup。
	LegacyBackupDir = ".mooth-upgrade-backup"

	// ModuleBackupPrefix 模块升级备份目录前缀（后接模块名）。
	ModuleBackupPrefix = UpgradeDir + "/backup-"
	// LegacyModuleBackupPrefix 旧落点前缀：仓根 .mooth-upgrade-backup-。
	LegacyModuleBackupPrefix = ".mooth-upgrade-backup-"

	// UpstreamDir 升级上游仓缓存目录。
	UpstreamDir = UpgradeDir + "/upstream"

	// GenBackupDir 脚手架生成物改写前的备份目录。
	GenBackupDir = Dir + "/gen-backup"
	// LegacyGenBackupDir 旧落点：仓根 .mooth-gen-backup。
	LegacyGenBackupDir = ".mooth-gen-backup"

	// IndexFile 市场模块索引。
	IndexFile = Dir + "/index.toml"
	// LegacyIndexFile 旧落点：仓根 .mooth-index.toml。
	LegacyIndexFile = ".mooth-index.toml"

	// MetaFile 市场仓元数据。
	MetaFile = Dir + "/market.toml"
	// LegacyMetaFile 旧落点：仓根 .mooth-market.toml。
	LegacyMetaFile = ".mooth-market.toml"
)

// exists 路径存在性判定（os.Lstat，不跟随符号链接；不可 stat 视同不存在）。
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// fromRoot 把仓根相对路径落成绝对路径。
func fromRoot(root, rel string) string {
	return filepath.Join(root, rel)
}

// Resolve 双读：新路径存在取新；否则旧路径存在取旧；均不存在返回
// (newRel, false)。永不报错——不可 stat 的路径视同不存在。
func Resolve(root, newRel, legacyRel string) (rel string, found bool) {
	if exists(fromRoot(root, newRel)) {
		return newRel, true
	}
	if exists(fromRoot(root, legacyRel)) {
		return legacyRel, true
	}
	return newRel, false
}

// RemoveLegacy 删除仓根旧路径；不存在为无事。
func RemoveLegacy(root, legacyRel string) error {
	if err := os.Remove(fromRoot(root, legacyRel)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// MigrateLegacy 旧路径迁移：旧不存在无事；新不存在则建父目录后
// os.Rename 搬运；两者都在则只删旧（新文件为准）。
func MigrateLegacy(root, newRel, legacyRel string) error {
	legacyPath := fromRoot(root, legacyRel)
	if !exists(legacyPath) {
		return nil
	}
	newPath := fromRoot(root, newRel)
	if exists(newPath) {
		return RemoveLegacy(root, legacyRel)
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return err
	}
	return os.Rename(legacyPath, newPath)
}

// EnsureIgnoredDir 确保目录存在；目录下 .gitignore 不存在时写入
// "*\n"（git 忽略整个目录内容），已有文件不覆盖。
func EnsureIgnoredDir(root, rel string) error {
	dir := fromRoot(root, rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	gitignore := filepath.Join(dir, ".gitignore")
	if exists(gitignore) {
		return nil
	}
	return os.WriteFile(gitignore, []byte("*\n"), 0o644)
}
