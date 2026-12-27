package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketrouting"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/postgres"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// The migrate command syncs the schema and registers the built-in default markets.
func main() {
	if loadError := godotenv.Load(); loadError != nil {
		log.Println("no .env file loaded, falling back to process environment")
	}

	applicationConfig := config.Load()
	currentTime := func() time.Time { return time.Now().UTC() }

	database, databaseError := postgres.NewDatabaseWithPool(
		applicationConfig.Database.DataSourceName(),
		postgres.DatabasePoolSettings{
			MaxOpenConns:    applicationConfig.Database.MaxOpenConns,
			MaxIdleConns:    applicationConfig.Database.MaxIdleConns,
			ConnMaxLifetime: applicationConfig.Database.ConnMaxLifetime,
			ConnMaxIdleTime: applicationConfig.Database.ConnMaxIdleTime,
		},
	)
	if databaseError != nil {
		log.Fatalf("failed to connect to database: %v", databaseError)
	}

	log.Printf("migrating database %q on %s:%s",
		applicationConfig.Database.Database,
		applicationConfig.Database.Host,
		applicationConfig.Database.Port,
	)

	// Several replicas start together, each with its own migrate step, so they take turns rather than race on the same tables.
	schemaMigrator := postgres.NewSchemaMigrator(database)
	if migrationError := schemaMigrator.Exclusively(context.Background(), func() error {
		migratedTables, migrateError := schemaMigrator.Migrate()
		if migrateError != nil {
			return fmt.Errorf("migration failed: %w", migrateError)
		}

		log.Printf("migration applied to %d table(s): %s",
			len(migratedTables),
			strings.Join(migratedTables, ", "),
		)

		// Registered once the schema stands, by the use case a person goes through: the migrator only knows structure.
		tradingSymbolUseCase := tradingsymbol.NewTradingSymbolUseCase(
			postgres.NewTradingSymbolRepository(database),
			postgres.NewKCandleRepository(database),
			// Default markets need no venue confirmation, so an empty router makes any lookup fail loudly.
			marketrouting.NewMarketRoutedSymbolLookupProxy(nil),
			currentTime,
			market.NewMarketCatalogDomain(applicationConfig.MarketRules),
		)

		// Deliberately not interruptible: it is short and idempotent, and a half-applied run is worse.
		registeredSymbols, registerError := tradingSymbolUseCase.RegisterDefaultTradingSymbols(
			context.Background())
		if registerError != nil {
			return fmt.Errorf("registering the default trading symbols failed: %w", registerError)
		}
		logRegistered("default trading symbols", registeredSymbols, "nothing to add")

		backfilledSymbols, backfillError := tradingSymbolUseCase.RegisterHeldTradingSymbols(
			context.Background())
		if backfillError != nil {
			return fmt.Errorf("backfilling held trading symbols failed: %w", backfillError)
		}
		logRegistered("held trading symbols", backfilledSymbols, "nothing to backfill")

		contractTradingSymbolUseCase := tradingsymbol.NewContractTradingSymbolUseCase(
			postgres.NewContractTradingSymbolRepository(database),
			postgres.NewKCandleContractRepository(database),
			nil,
			currentTime,
		)
		backfilledContracts, contractBackfillError := contractTradingSymbolUseCase.
			RegisterHeldContractTradingSymbols(context.Background())
		if contractBackfillError != nil {
			return fmt.Errorf("backfilling held contract trading symbols failed: %w", contractBackfillError)
		}
		logRegistered("held contract trading symbols", backfilledContracts, "nothing to backfill")

		return nil
	}); migrationError != nil {
		log.Fatalf("%v", migrationError)
	}
}

// logRegistered says which symbols were registered, or the given words when all of them already were.
func logRegistered(subject string, symbols []string, nothingToDo string) {
	if len(symbols) == 0 {
		log.Printf("%s: already registered, %s", subject, nothingToDo)
		return
	}

	log.Printf("%s: registered %d new (%s)", subject, len(symbols), strings.Join(symbols, ", "))
}
