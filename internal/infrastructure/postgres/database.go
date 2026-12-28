package postgres

import (
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// slowQueryThreshold matches GORM's default; the custom logger exists only for the not-found flag.
const slowQueryThreshold = 200 * time.Millisecond

const (
	defaultMaxOpenConns    = 25
	defaultMaxIdleConns    = 10
	defaultConnMaxLifetime = 30 * time.Minute
	defaultConnMaxIdleTime = 5 * time.Minute
)

// DatabasePoolSettings bounds how many PostgreSQL connections one process keeps open and how long they live.
type DatabasePoolSettings struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// DefaultDatabasePoolSettings returns conservative connection pool limits suited to a multi-replica PostgreSQL deployment.
func DefaultDatabasePoolSettings() DatabasePoolSettings {
	return DatabasePoolSettings{
		MaxOpenConns:    defaultMaxOpenConns,
		MaxIdleConns:    defaultMaxIdleConns,
		ConnMaxLifetime: defaultConnMaxLifetime,
		ConnMaxIdleTime: defaultConnMaxIdleTime,
	}
}

// Normalized replaces non-positive pool values with defaults and clamps MaxIdleConns to MaxOpenConns.
func (d DatabasePoolSettings) Normalized() DatabasePoolSettings {
	defaults := DefaultDatabasePoolSettings()
	if d.MaxOpenConns <= 0 {
		d.MaxOpenConns = defaults.MaxOpenConns
	}
	if d.MaxIdleConns <= 0 {
		d.MaxIdleConns = defaults.MaxIdleConns
	}
	if d.MaxIdleConns > d.MaxOpenConns {
		d.MaxIdleConns = d.MaxOpenConns
	}
	if d.ConnMaxLifetime <= 0 {
		d.ConnMaxLifetime = defaults.ConnMaxLifetime
	}
	if d.ConnMaxIdleTime <= 0 {
		d.ConnMaxIdleTime = defaults.ConnMaxIdleTime
	}

	return d
}

// NewDatabaseWithPool opens the PostgreSQL connection without touching the schema and applies the normalized connection pool limits on the
// underlying sql.DB. It keeps "record not found" out of the log, because empty reads are expected answers here.
func NewDatabaseWithPool(dataSourceName string, poolSettings DatabasePoolSettings) (*gorm.DB, error) {
	database, openError := gorm.Open(postgres.Open(dataSourceName), &gorm.Config{
		Logger: logger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			logger.Config{
				SlowThreshold:             slowQueryThreshold,
				LogLevel:                  logger.Warn,
				IgnoreRecordNotFoundError: true,
				Colorful:                  true,
			},
		),
	})
	if openError != nil {
		return nil, fmt.Errorf("open postgres connection: %w", openError)
	}

	sqlDatabase, dbError := database.DB()
	if dbError != nil {
		return nil, fmt.Errorf("access underlying sql database: %w", dbError)
	}

	normalized := poolSettings.Normalized()
	sqlDatabase.SetMaxOpenConns(normalized.MaxOpenConns)
	sqlDatabase.SetMaxIdleConns(normalized.MaxIdleConns)
	sqlDatabase.SetConnMaxLifetime(normalized.ConnMaxLifetime)
	sqlDatabase.SetConnMaxIdleTime(normalized.ConnMaxIdleTime)

	return database, nil
}
