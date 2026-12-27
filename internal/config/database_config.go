package config

import (
	"fmt"
	"time"
)

type DatabaseConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Database        string
	SslMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

func newDatabaseConfig() DatabaseConfig {
	return DatabaseConfig{
		Host:            stringWithDefault("POSTGRES_HOST", "localhost"),
		Port:            stringWithDefault("POSTGRES_PORT", "5432"),
		User:            stringWithDefault("POSTGRES_USER", "postgres"),
		Password:        stringWithDefault("POSTGRES_PASSWORD", "postgres"),
		Database:        stringWithDefault("POSTGRES_DATABASE", "go_trading"),
		SslMode:         stringWithDefault("POSTGRES_SSL_MODE", "disable"),
		MaxOpenConns:    positiveIntWithDefault("POSTGRES_MAX_OPEN_CONNS", 25),
		MaxIdleConns:    positiveIntWithDefault("POSTGRES_MAX_IDLE_CONNS", 10),
		ConnMaxLifetime: positiveDurationWithDefault("POSTGRES_CONN_MAX_LIFETIME_MINUTES", 30, time.Minute),
		ConnMaxIdleTime: positiveDurationWithDefault("POSTGRES_CONN_MAX_IDLE_TIME_MINUTES", 5, time.Minute),
	}.consistent()
}

// consistent caps idle connections at the open limit so the pool never tries to keep more idle connections than it may open.
func (databaseConfig DatabaseConfig) consistent() DatabaseConfig {
	if databaseConfig.MaxIdleConns > databaseConfig.MaxOpenConns {
		databaseConfig.MaxIdleConns = databaseConfig.MaxOpenConns
	}

	return databaseConfig
}

func (databaseConfig DatabaseConfig) DataSourceName() string {
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		databaseConfig.Host,
		databaseConfig.Port,
		databaseConfig.User,
		databaseConfig.Password,
		databaseConfig.Database,
		databaseConfig.SslMode,
	)
}
