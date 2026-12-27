package config_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/config"
)

func TestLoadReadsDatabasePoolSettings(t *testing.T) {
	defaults := config.DatabaseConfig{
		Host:            "localhost",
		Port:            "5432",
		User:            "postgres",
		Password:        "postgres",
		Database:        "go_trading",
		SslMode:         "disable",
		MaxOpenConns:    25,
		MaxIdleConns:    10,
		ConnMaxLifetime: 30 * time.Minute,
		ConnMaxIdleTime: 5 * time.Minute,
	}

	testCases := []struct {
		name        string
		environment map[string]string
		expected    config.DatabaseConfig
	}{
		{name: "nothing set gives defaults", expected: defaults},
		{
			name: "usable pool overrides are applied",
			environment: map[string]string{
				"POSTGRES_MAX_OPEN_CONNS":             "40",
				"POSTGRES_MAX_IDLE_CONNS":             "15",
				"POSTGRES_CONN_MAX_LIFETIME_MINUTES":  "60",
				"POSTGRES_CONN_MAX_IDLE_TIME_MINUTES": "10",
			},
			expected: config.DatabaseConfig{
				Host:            "localhost",
				Port:            "5432",
				User:            "postgres",
				Password:        "postgres",
				Database:        "go_trading",
				SslMode:         "disable",
				MaxOpenConns:    40,
				MaxIdleConns:    15,
				ConnMaxLifetime: 60 * time.Minute,
				ConnMaxIdleTime: 10 * time.Minute,
			},
		},
		{
			name: "zero, negative and unreadable pool values fall back to defaults",
			environment: map[string]string{
				"POSTGRES_MAX_OPEN_CONNS":             "0",
				"POSTGRES_MAX_IDLE_CONNS":             "-4",
				"POSTGRES_CONN_MAX_LIFETIME_MINUTES":  "forever",
				"POSTGRES_CONN_MAX_IDLE_TIME_MINUTES": "0",
			},
			expected: defaults,
		},
		{
			name: "idle connections above open connections are clamped to open connections",
			environment: map[string]string{
				"POSTGRES_MAX_OPEN_CONNS": "8",
				"POSTGRES_MAX_IDLE_CONNS": "20",
			},
			expected: config.DatabaseConfig{
				Host:            "localhost",
				Port:            "5432",
				User:            "postgres",
				Password:        "postgres",
				Database:        "go_trading",
				SslMode:         "disable",
				MaxOpenConns:    8,
				MaxIdleConns:    8,
				ConnMaxLifetime: 30 * time.Minute,
				ConnMaxIdleTime: 5 * time.Minute,
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			for key, value := range testCase.environment {
				t.Setenv(key, value)
			}

			assert.Equal(t, testCase.expected, config.Load().Database)
		})
	}
}

func TestLoadReadsAuthUserCacheTtl(t *testing.T) {
	testCases := []struct {
		name        string
		environment string
		set         bool
		expected    time.Duration
	}{
		{name: "nothing set uses thirty seconds", expected: 30 * time.Second},
		{name: "positive override is applied", environment: "45", set: true, expected: 45 * time.Second},
		{name: "zero disables caching", environment: "0", set: true, expected: 0},
		{name: "negative falls back to default", environment: "-10", set: true, expected: 30 * time.Second},
		{name: "unreadable falls back to default", environment: "forever", set: true, expected: 30 * time.Second},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.set {
				t.Setenv("AUTH_USER_CACHE_TTL_SECONDS", testCase.environment)
			}

			assert.Equal(t, testCase.expected, config.Load().Authentication.UserCacheTtl)
		})
	}
}
