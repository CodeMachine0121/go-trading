package persistence_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

// goldenSchemaName is a schema of its own, because other storage tests reshape public on purpose.
const goldenSchemaName = "schema_golden"

// schemaDescriptionStatement lists every table, column, constraint and index, one line each and sorted by name, so
// that the order of columns in a table does not matter. Constraints are limited to the listed types because
// PostgreSQL 18 also reports NOT NULL as constraints; the column lines already cover those.
const schemaDescriptionStatement = `
SELECT line FROM (
	SELECT 1 AS section, class.relname::text AS table_name, '' AS item_name, 'table ' || class.relname AS line
	FROM pg_class class
	WHERE class.relnamespace = current_schema()::regnamespace AND class.relkind IN ('r', 'p')
	UNION ALL
	SELECT 2, class.relname, attribute.attname,
		'column ' || class.relname || '.' || attribute.attname ||
		' | ' || format_type(attribute.atttypid, attribute.atttypmod) ||
		' | ' || CASE WHEN attribute.attnotnull THEN 'not null' ELSE 'null' END ||
		' | default ' || coalesce(pg_get_expr(columnDefault.adbin, columnDefault.adrelid), 'none') ||
		' | identity ' || CASE attribute.attidentity WHEN '' THEN 'none' ELSE attribute.attidentity::text END
	FROM pg_attribute attribute
	JOIN pg_class class ON class.oid = attribute.attrelid
	LEFT JOIN pg_attrdef columnDefault
		ON columnDefault.adrelid = attribute.attrelid AND columnDefault.adnum = attribute.attnum
	WHERE class.relnamespace = current_schema()::regnamespace AND class.relkind IN ('r', 'p')
		AND attribute.attnum > 0 AND NOT attribute.attisdropped
	UNION ALL
	SELECT 3, class.relname, tableConstraint.conname,
		'constraint ' || class.relname || '.' || tableConstraint.conname ||
		' | ' || tableConstraint.contype::text || ' | ' || pg_get_constraintdef(tableConstraint.oid)
	FROM pg_constraint tableConstraint
	JOIN pg_class class ON class.oid = tableConstraint.conrelid
	WHERE tableConstraint.connamespace = current_schema()::regnamespace
		AND tableConstraint.contype IN ('p', 'f', 'u', 'c', 'x')
	UNION ALL
	SELECT 4, class.relname, indexClass.relname,
		'index ' || class.relname || '.' || indexClass.relname ||
		' | ' || replace(pg_get_indexdef(tableIndex.indexrelid), quote_ident(current_schema()) || '.', '')
	FROM pg_index tableIndex
	JOIN pg_class class ON class.oid = tableIndex.indrelid
	JOIN pg_class indexClass ON indexClass.oid = tableIndex.indexrelid
	WHERE class.relnamespace = current_schema()::regnamespace
) AS description
ORDER BY section, table_name COLLATE "C", item_name COLLATE "C"`

// newGoldenSchemaDatabase opens an empty schema of its own; the single connection keeps the search path in force.
func newGoldenSchemaDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	database, openError := persistence.NewDatabaseWithPool(
		testDataSourceName(t), persistence.DatabasePoolSettings{MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, openError)
	database.Logger = logger.Discard

	dropStatement := `DROP SCHEMA IF EXISTS ` + goldenSchemaName + ` CASCADE`
	t.Cleanup(func() {
		assert.NoError(t, database.Exec(dropStatement).Error)
		connection, connectionError := database.DB()
		if assert.NoError(t, connectionError) {
			assert.NoError(t, connection.Close())
		}
	})
	require.NoError(t, database.Exec(dropStatement).Error)
	require.NoError(t, database.Exec(`CREATE SCHEMA `+goldenSchemaName).Error)
	require.NoError(t, database.Exec(`SET search_path TO `+goldenSchemaName).Error)

	return database
}

func describeSchema(t *testing.T, database *gorm.DB) string {
	t.Helper()
	lines := []string{}
	require.NoError(t, database.WithContext(t.Context()).Raw(schemaDescriptionStatement).Scan(&lines).Error)

	return strings.Join(lines, "\n") + "\n"
}

// assertGolden compares with the recorded file; UPDATE_GOLDEN rewrites it, except in CI, which must not approve its own change.
func assertGolden(t *testing.T, fileName string, actual string) {
	t.Helper()
	goldenPath := filepath.Join("testdata", fileName)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.Empty(t, os.Getenv("CI"), "UPDATE_GOLDEN must not be set in CI")
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(goldenPath, []byte(actual), 0o600))
	}

	expected, readError := os.ReadFile(goldenPath)
	require.NoError(t, readError)
	assert.Equal(t, string(expected), actual)
}

func TestMigratedSchemaIsTheRecordedOne(t *testing.T) {
	database := newGoldenSchemaDatabase(t)

	_, firstMigrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, firstMigrateError)
	migratedSchema := describeSchema(t, database)
	assertGolden(t, "schema.golden.txt", migratedSchema)

	// The recorded schema is the one an up-to-date database has, so migrating it again must change nothing.
	_, secondMigrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, secondMigrateError)
	assert.Equal(t, migratedSchema, describeSchema(t, database))
}
