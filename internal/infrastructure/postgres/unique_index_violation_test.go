package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestViolatesUniqueIndex_OnlyTheNamedUniqueIndexIsTakenForItsRule(t *testing.T) {
	const indexName = "idx_strategy_bots_owner_name"
	tests := []struct {
		name       string
		writeError error
		isBroken   bool
	}{
		{name: "the index itself", writeError: &pgconn.PgError{Code: "23505", ConstraintName: indexName}, isBroken: true},
		{
			name:       "the index itself, reported from further down",
			writeError: fmt.Errorf("commit: %w", &pgconn.PgError{Code: "23505", ConstraintName: indexName}),
			isBroken:   true,
		},
		{name: "another unique index", writeError: &pgconn.PgError{Code: "23505", ConstraintName: "StrategyBots_pkey"}},
		{name: "another kind of violation", writeError: &pgconn.PgError{Code: "23503", ConstraintName: indexName}},
		{name: "a failure that is not the database's", writeError: errors.New("connection reset")},
		{name: "no failure"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.isBroken, violatesUniqueIndex(tt.writeError, indexName))
		})
	}
}
