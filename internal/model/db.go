package model

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/zjb9151/svn-server-next/internal/config"
)

// Open connects to the metadata database and runs migrations when migrate is true.
func Open(c config.DatabaseConfig, migrate bool) (*gorm.DB, error) {
	var dial gorm.Dialector
	switch c.Driver {
	case "sqlite":
		if err := os.MkdirAll(filepath.Dir(c.DSN), 0o755); err != nil {
			return nil, err
		}
		// WAL + busy timeout: the hook-runner process writes run logs concurrently with the server.
		dial = sqlite.Open(c.DSN + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	case "mysql":
		dial = mysql.Open(c.DSN)
	case "postgres":
		dial = postgres.Open(c.DSN)
	default:
		return nil, fmt.Errorf("不支持的数据库类型: %s", c.Driver)
	}
	db, err := gorm.Open(dial, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	if c.Driver == "sqlite" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, err
		}
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetConnMaxLifetime(time.Hour)
	}
	if migrate {
		if err := db.AutoMigrate(All()...); err != nil {
			return nil, fmt.Errorf("数据库迁移失败: %w", err)
		}
		// Older resolved alerts predate read/handling timestamps; treat them as read and backfill times.
		db.Model(&SysAlert{}).Where("resolved = ? AND resolved_at IS NULL", true).UpdateColumn("resolved_at", gorm.Expr("created_at"))
		db.Model(&SysAlert{}).Where("resolved = ? AND read_at IS NULL", true).UpdateColumn("read_at", gorm.Expr("created_at"))
		db.Model(&SysAlert{}).Where("resolved = ? AND (is_read = ? OR is_read IS NULL)", true, false).Update("is_read", true)
	}
	return db, nil
}
