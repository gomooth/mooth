package demo

import (
	"context"
	"fmt"
	"log/slog"

	"gorm.io/gorm"

	"server-api/internal/database"
	"server-api/internal/global"
	"server-api/internal/registry"
	"server-api/modules/demo/internal/dao"
	"server-api/modules/demo/internal/model"
)

// registerMigration 登记模块迁移：表所有权归模块（ 分布式迁移），
// 操作模型即 DDL 权威；迁移禁建外键，索引一律 gorm 自动命名。
func registerMigration() {
	registry.RegisterMigration(migrate)

	for _, m := range []registry.Migration{
		{
			Name:      "0001_demo_add_probe_table",
			Up:        migrateAddProbeTable,
			DBConnect: dao.DBName,
			Checksum:  "20260102",
		},
		// NOTE: 新迁移在此登记（新表/索引一律追加新编号，不回填既有迁移）
	} {
		if err := registry.RegisterMigrationVersioned(m); err != nil {
			slog.Warn("demo migration registration failed", "migration", m.Name, "err", err)
		}
	}
}

// migrate AutoMigrate 本模块全部表（幂等）。
func migrate(ctx context.Context) error {
	db, err := global.Database().Get(dao.DBName())
	if err != nil {
		return fmt.Errorf("demo migrate: get db failed: %w", err)
	}

	tables := map[any]string{
		// NOTE: 新表在此登记（模型声明在 internal/model 后追加）
	}
	for table, comment := range tables {
		if err := database.AutoMigrateWithComment(db, table, comment); err != nil {
			return fmt.Errorf("demo migrate %T failed: %w", table, err)
		}
	}
	return nil
}

// migrateAddProbeTable 0001 add_probe_table。Up 须幂等（MySQL DDL 隐式提交，
// 至少一次语义）；执行取决于启动态时返回 database.ErrMigrationSkipped 跳过。
func migrateAddProbeTable(_ context.Context, db *gorm.DB) error {
	if err := database.AutoMigrateWithComment(db, &model.Probe{}, "探针"); err != nil {
		return fmt.Errorf("demo migrate %T failed: %w", &model.Probe{}, err)
	}
	return nil
}
