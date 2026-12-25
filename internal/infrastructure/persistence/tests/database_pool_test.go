package persistence_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

func TestDatabasePoolSettingsNormalized(t *testing.T) {
	defaults := persistence.DefaultDatabasePoolSettings()

	testCases := []struct {
		name     string
		input    persistence.DatabasePoolSettings
		expected persistence.DatabasePoolSettings
	}{
		{
			name:     "zero values receive defaults",
			input:    persistence.DatabasePoolSettings{},
			expected: defaults,
		},
		{
			name: "negative values receive defaults",
			input: persistence.DatabasePoolSettings{
				MaxOpenConns:    -1,
				MaxIdleConns:    -5,
				ConnMaxLifetime: -time.Minute,
				ConnMaxIdleTime: -time.Second,
			},
			expected: defaults,
		},
		{
			name: "valid values are preserved",
			input: persistence.DatabasePoolSettings{
				MaxOpenConns:    40,
				MaxIdleConns:    12,
				ConnMaxLifetime: 45 * time.Minute,
				ConnMaxIdleTime: 8 * time.Minute,
			},
			expected: persistence.DatabasePoolSettings{
				MaxOpenConns:    40,
				MaxIdleConns:    12,
				ConnMaxLifetime: 45 * time.Minute,
				ConnMaxIdleTime: 8 * time.Minute,
			},
		},
		{
			name: "idle limit greater than open limit is clamped to open limit",
			input: persistence.DatabasePoolSettings{
				MaxOpenConns:    6,
				MaxIdleConns:    15,
				ConnMaxLifetime: 20 * time.Minute,
				ConnMaxIdleTime: 3 * time.Minute,
			},
			expected: persistence.DatabasePoolSettings{
				MaxOpenConns:    6,
				MaxIdleConns:    6,
				ConnMaxLifetime: 20 * time.Minute,
				ConnMaxIdleTime: 3 * time.Minute,
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, testCase.input.Normalized())
		})
	}
}

func TestNewDatabaseWithPoolAppliesConfiguredLimits(t *testing.T) {
	dataSourceName := os.Getenv("TEST_POSTGRES_DSN")
	if dataSourceName == "" {
		t.Skip("TEST_POSTGRES_DSN is not set; skipping storage tests")
	}

	database, openError := persistence.NewDatabaseWithPool(
		dataSourceName,
		persistence.DatabasePoolSettings{
			MaxOpenConns:    12,
			MaxIdleConns:    6,
			ConnMaxLifetime: 20 * time.Minute,
			ConnMaxIdleTime: 4 * time.Minute,
		},
	)
	require.NoError(t, openError)

	sqlDatabase, dbError := database.DB()
	require.NoError(t, dbError)
	t.Cleanup(func() {
		_ = sqlDatabase.Close()
	})

	assert.Equal(t, 12, sqlDatabase.Stats().MaxOpenConnections)
}
