package system

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
