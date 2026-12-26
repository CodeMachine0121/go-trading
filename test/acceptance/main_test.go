//go:build acceptance

// Package acceptance drives the programs from outside: cmd/migrate and cmd/server run as they are released, against a
// real PostgreSQL, and are only spoken to over HTTP. Everybody they would call outside is played by outsideWorld.
package acceptance

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// prepared is what all tests share: the built programs, and a migrated database each test gets a copy of.
var prepared struct {
	folder   string
	address  *pgx.ConnConfig
	template string
}

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dataSourceName := os.Getenv("TEST_POSTGRES_DSN")
	if dataSourceName == "" {
		// Every test skips itself, so that the skip shows.
		return m.Run()
	}

	ctx := context.Background()
	address, err := pgx.ParseConfig(dataSourceName)
	if err != nil {
		log.Printf("read TEST_POSTGRES_DSN: %v", err)
		return 1
	}
	if !strings.HasSuffix(address.Database, "_test") {
		log.Printf("the database of TEST_POSTGRES_DSN must end in _test, not %q", address.Database)
		return 1
	}
	folder, err := os.MkdirTemp("", "go-trading-acceptance-")
	if err != nil {
		log.Print(err)
		return 1
	}
	defer func() { _ = os.RemoveAll(folder) }()

	build := exec.CommandContext(ctx, "go", "build", "-o", folder+string(filepath.Separator), "./cmd/server", "./cmd/migrate")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		log.Printf("build the programs: %v\n%s", err, output)
		return 1
	}

	prepared.folder, prepared.address = folder, address
	prepared.template = "acceptance_" + strings.ToLower(rand.Text()) + "_test"
	if err := administer(ctx, "CREATE DATABASE "+prepared.template); err != nil {
		log.Print(err)
		return 1
	}
	defer func() {
		if err := administer(ctx, "DROP DATABASE "+prepared.template+" WITH (FORCE)"); err != nil {
			log.Print(err)
		}
	}()
	// Twice, because a release migrates a database that is already up to date.
	for range 2 {
		migrate := exec.CommandContext(ctx, filepath.Join(folder, "migrate"))
		migrate.Dir, migrate.Env = folder, databaseEnvironment(prepared.template)
		if output, err := migrate.CombinedOutput(); err != nil {
			log.Printf("migrate: %v\n%s", err, output)
			return 1
		}
	}

	return m.Run()
}

// administer runs one statement in the database the tests were given, which itself is left as it is.
func administer(ctx context.Context, statement string) error {
	connection, err := pgx.ConnectConfig(ctx, prepared.address.Copy())
	if err != nil {
		return fmt.Errorf("reach the database: %w", err)
	}
	defer func() { _ = connection.Close(ctx) }()
	if _, err := connection.Exec(ctx, statement); err != nil {
		return fmt.Errorf("%s: %w", statement, err)
	}

	return nil
}

func databaseEnvironment(database string) []string {
	return []string{
		"POSTGRES_HOST=" + prepared.address.Host, fmt.Sprintf("POSTGRES_PORT=%d", prepared.address.Port),
		"POSTGRES_USER=" + prepared.address.User, "POSTGRES_PASSWORD=" + prepared.address.Password,
		"POSTGRES_DATABASE=" + database, "POSTGRES_SSL_MODE=disable",
	}
}
