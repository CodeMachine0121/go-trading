package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDatabasePoolSettings_Normalized(t *testing.T) {
	defaults := DefaultDatabasePoolSettings()

	testCases := []struct {
		name     string
		input    DatabasePoolSettings
		expected DatabasePoolSettings
	}{
		{
			name:     "zero values receive defaults",
			input:    DatabasePoolSettings{},
			expected: defaults,
		},
		{
			name: "negative values receive defaults",
			input: DatabasePoolSettings{
				MaxOpenConns:    -1,
				MaxIdleConns:    -5,
				ConnMaxLifetime: -time.Minute,
				ConnMaxIdleTime: -time.Second,
			},
			expected: defaults,
		},
		{
			name: "valid values are preserved",
			input: DatabasePoolSettings{
				MaxOpenConns:    40,
				MaxIdleConns:    12,
				ConnMaxLifetime: 45 * time.Minute,
				ConnMaxIdleTime: 8 * time.Minute,
			},
			expected: DatabasePoolSettings{
				MaxOpenConns:    40,
				MaxIdleConns:    12,
				ConnMaxLifetime: 45 * time.Minute,
				ConnMaxIdleTime: 8 * time.Minute,
			},
		},
		{
			name: "idle limit greater than open limit is clamped to open limit",
			input: DatabasePoolSettings{
				MaxOpenConns:    6,
				MaxIdleConns:    15,
				ConnMaxLifetime: 20 * time.Minute,
				ConnMaxIdleTime: 3 * time.Minute,
			},
			expected: DatabasePoolSettings{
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
