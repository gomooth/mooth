package demo

import (
	"context"
	"fmt"
	"log/slog"

	"gorm.io/gorm"

	"server-api/internal/database"
	"server-api/internal/global"
	"server-api/internal/registry"

	// "server-api/modules/demo/internal/model" // NOTE: 登记首个表后解开此 import
	"server-api/modules/demo/internal/dao"
)

// registerMigration 登记模块迁移：表所有权归模块（ 分布式迁移），
// 操作模型即 DDL 权威；迁移禁建外键，索引一律 gorm 自动命名。
func registerMigration() {
	registry.RegisterMigration(migrate)

	for _, m := range []registry.Migration{
		{
			Name:      "0001_demo_add_status_index",
			Up:        migrateAddStatusIndex,
			DBConnect: dao.DBName,
			Checksum:  "20260102",
		},
		{
			Name:      "0002_demo_add_note_col",
			Up:        migrateAddNoteCol,
			DBConnect: dao.DBName,
			Checksum:  "20260103",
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

// migrateAddStatusIndex 0001 add_status_index。Up 须幂等（MySQL DDL 隐式提交，
// 至少一次语义）；执行取决于启动态时返回 database.ErrMigrationSkipped 跳过。
func migrateAddStatusIndex(_ context.Context, db *gorm.DB) error {
	// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）；
	// 补齐业务后删除下一行的跳过哨兵——哨兵使本条不记账、每次启动重新参与
	return database.ErrMigrationSkipped
}

// migrateAddNoteCol 0002 add_note_col。Up 须幂等（MySQL DDL 隐式提交，
// 至少一次语义）；执行取决于启动态时返回 database.ErrMigrationSkipped 跳过。
func migrateAddNoteCol(_ context.Context, db *gorm.DB) error {
	// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）；
	// 补齐业务后删除下一行的跳过哨兵——哨兵使本条不记账、每次启动重新参与
	return database.ErrMigrationSkipped
}
