// Package synthmarket 自包含合成市场仓构建器（e2e 夹具专用——非生产面，
// 无任何生产调用方）。安装/升级 e2e 共用：本地 git 仓自造 v1.0.0/v2.0.0
// tag（v2 带模型字段新增与文件变更）——契约验证不依赖真实市场仓 tag 状态，
// 对「仓历史重整→tag 悬空」免疫。
package synthmarket

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// 合成模块源内容：最小可编译形态（fwmod.IModule 两方法 + 模型字段集 +
// service），.mooth-module 与真实 rbac 同锚（特征闸对拍真模板锚点）。
const (
	ModuleGo = `package rbac

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

// Register 装配相位（合成模块零接线——生命周期协议最小实现）。
func (m *module) Register() {}

// Release 释放相位。
func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`

	ModelV1 = `package model

type Thing struct {
	ID   int64
	Name string
}
`

	ModelV2 = `package model

type Thing struct {
	ID     int64
	Name   string
	Remark string
}
`

	SvcV1 = "package rbac\n\nfunc Hello() string { return \"v1\" }\n"
	SvcV2 = "package rbac\n\nfunc Hello() string { return \"v2\" }\n"

	ModuleMeta = `# 模块安装前置声明（安装器据此对拍目标模板仓——特征缺失即拒绝安装
# 并给出升级指引，杜绝装完编译红）
name = "rbac"
requires = [
    "internal/registry/registry.go:func RegisterAdminRoleCheck",
    "internal/registry/registry.go:func RegisterAdminLoginGate",
    "internal/config/project.go:Extras map[string]interface{}",
]
`
)

// Build 在 dir 下构建合成市场仓：v1 提交打 tag v1.0.0；v2 变更（模型加
// 字段 + service 改行）提交打 tag v2.0.0。返回仓路径。
func Build(dir string) (string, error) {
	write := func(rel, content string) error {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(content), 0o644)
	}
	git := func(args ...string) error {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %v: %w\n%s", args, err, out)
		}
		return nil
	}
	commit := func(msg string) error {
		if err := git("add", "-A"); err != nil {
			return err
		}
		return git("-c", "user.name=mooth-e2e", "-c", "user.email=e2e@mooth.invalid",
			"commit", "-q", "-m", msg)
	}

	for rel, content := range map[string]string{
		"modules/rbac/module.go":               ModuleGo,
		"modules/rbac/.mooth-module":           ModuleMeta,
		"modules/rbac/internal/model/thing.go": ModelV1,
		"modules/rbac/service.go":              SvcV1,
		"modules/modules.go":                   "package modules\n",
	} {
		if err := write(rel, content); err != nil {
			return "", err
		}
	}
	if err := git("init", "-q"); err != nil {
		return "", err
	}
	if err := commit("v1"); err != nil {
		return "", err
	}
	if err := git("tag", "v1.0.0"); err != nil {
		return "", err
	}

	if err := write("modules/rbac/internal/model/thing.go", ModelV2); err != nil {
		return "", err
	}
	if err := write("modules/rbac/service.go", SvcV2); err != nil {
		return "", err
	}
	if err := commit("v2"); err != nil {
		return "", err
	}
	if err := git("tag", "v2.0.0"); err != nil {
		return "", err
	}
	return dir, nil
}
