package database

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"yingce/backend/internal/logging"

	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Config struct {
	Driver  string
	DSN     string
	DataDir string
}

func Open(config Config) (*gorm.DB, error) {
	driver := strings.ToLower(strings.TrimSpace(config.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	switch driver {
	case "sqlite":
		dsn := strings.TrimSpace(config.DSN)
		if dsn == "" {
			if err := os.MkdirAll(config.DataDir, 0o755); err != nil {
				return nil, err
			}
			dsn = config.DataDir + "/open_ai_canvas.db?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on&_synchronous=NORMAL"
		}
		return gorm.Open(sqlite.Open(immediateTransactionDSN(dsn)), &gorm.Config{Logger: logging.GormLogger()})
	case "postgres", "postgresql":
		dsn := strings.TrimSpace(config.DSN)
		if dsn == "" {
			return nil, errors.New("PostgreSQL 模式必须配置 DATABASE_URL")
		}
		return gorm.Open(postgres.New(postgres.Config{
			DSN:          dsn,
			OptionOpenDB: []stdlib.OptionOpenDB{stdlib.OptionBeforeConnect(configurePostgresConnection)},
		}), &gorm.Config{Logger: logging.GormLogger()})
	default:
		return nil, fmt.Errorf("不支持的数据库驱动：%s", driver)
	}
}

// immediateTransactionDSN makes SQLite transactions take the write lock when
// BEGIN runs. A deferred transaction that reads first holds a WAL snapshot it
// cannot upgrade later, so a concurrent writer surfaces as "database is locked"
// even with busy_timeout set; BEGIN IMMEDIATE lets busy_timeout serialise the
// writers instead.
func immediateTransactionDSN(dsn string) string {
	queryStart := strings.IndexByte(dsn, '?')
	if queryStart < 0 {
		return dsn + "?_txlock=immediate"
	}
	for _, part := range strings.Split(dsn[queryStart+1:], "&") {
		key, value, _ := strings.Cut(part, "=")
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "_txlock":
			// An explicit policy (deferred/immediate/exclusive) always wins.
			return dsn
		case "mode":
			if strings.EqualFold(strings.TrimSpace(value), "ro") {
				// Read-only connections must not begin with a write lock.
				return dsn
			}
		}
	}
	return dsn + "&_txlock=immediate"
}

func ConfigurePool(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	if db.Dialector.Name() == "postgres" {
		sqlDB.SetMaxOpenConns(30)
		sqlDB.SetMaxIdleConns(10)
		return nil
	}
	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(4)
	return nil
}
