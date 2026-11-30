// Package audit Audit 领域模块（fixture 最小形态：清单重生成对拍用）。
package audit

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
