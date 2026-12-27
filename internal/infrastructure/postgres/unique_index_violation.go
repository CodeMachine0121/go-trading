package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

const uniqueViolationCode = "23505"

// violatesUniqueIndex tells one broken unique index from every other failure, so only the rule that index stands for is reported as a refusal and the rest stay faults. The database decides, never an earlier read, since a check before a write lets concurrent requests both pass.
func violatesUniqueIndex(writeError error, indexName string) bool {
	postgresError, isPostgresError := errors.AsType[*pgconn.PgError](writeError)

	return isPostgresError && postgresError.Code == uniqueViolationCode && postgresError.ConstraintName == indexName
}
