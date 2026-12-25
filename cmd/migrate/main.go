package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/joho/godotenv"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

// The migrate command syncs the schema and registers the built-in default markets.
func main() {
	if loadError := godotenv.Load(); loadError != nil {
		log.Println("no .env file loaded, falling back to process environment")
	}

	applicationConfig := config.Load()

	database, databaseError := persistence.NewDatabaseWithPool(
		applicationConfig.Database.DataSourceName(),
		persistence.DatabasePoolSettings{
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
	schemaMigrator := persistence.NewSchemaMigrator(database)
	if migrationError := schemaMigrator.Exclusively(context.Background(), func() error {
		migratedTables, migrateError := schemaMigrator.Migrate()
		if migrateError != nil {
			return fmt.Errorf("migration failed: %w", migrateError)
		}

		log.Printf("migration applied to %d table(s): %s",
			len(migratedTables),
			strings.Join(migratedTables, ", "),
		)

		// 建好結構之後才登錄：登錄是業務動作，走 domain，不塞進只管結構的 migrator。
		tradingSymbolApplication := application.NewTradingSymbolApplication(
			// Default markets need no venue confirmation, so an empty router makes any lookup fail loudly.
			service.NewTradingSymbolService(
				persistence.NewTradingSymbolRepository(database),
				persistence.NewKCandleRepository(database),
				marketdata.NewMarketRoutedSymbolLookupProxy(nil),
				clock.NewSystemClockProxy(),
				domains.NewMarketCatalogDomain(applicationConfig.MarketRules),
			),
			// No ingestion: registering defaults never touches the watchlist, and nil fails loudly if it does.
			nil,
		)

		// Deliberately not interruptible: it is short and idempotent, and a half-applied run is worse.
		registeredSymbols, registerError := tradingSymbolApplication.RegisterDefaultTradingSymbols(
			context.Background())
		if registerError != nil {
			return fmt.Errorf("registering the default trading symbols failed: %w", registerError)
		}

		if len(registeredSymbols) == 0 {
			log.Print("default trading symbols: already registered, nothing to add")
		} else {
			log.Printf("default trading symbols: registered %d new (%s)",
				len(registeredSymbols),
				strings.Join(registeredSymbols, ", "),
			)
		}

		backfilledSymbols, backfillError := tradingSymbolApplication.RegisterHeldTradingSymbols(
			context.Background())
		if backfillError != nil {
			return fmt.Errorf("backfilling held trading symbols failed: %w", backfillError)
		}
		if len(backfilledSymbols) == 0 {
			log.Print("held trading symbols: already registered, nothing to backfill")
		} else {
			log.Printf("held trading symbols: registered %d new (%s)",
				len(backfilledSymbols),
				strings.Join(backfilledSymbols, ", "),
			)
		}

		contractTradingSymbolApplication := application.NewContractTradingSymbolApplication(
			service.NewContractTradingSymbolService(
				persistence.NewContractTradingSymbolRepository(database),
				persistence.NewKCandleContractRepository(database),
				nil,
				clock.NewSystemClockProxy(),
			),
			nil,
			nil,
			nil,
			nil,
		)
		backfilledContracts, contractBackfillError := contractTradingSymbolApplication.
			RegisterHeldContractTradingSymbols(context.Background())
		if contractBackfillError != nil {
			return fmt.Errorf("backfilling held contract trading symbols failed: %w", contractBackfillError)
		}
		if len(backfilledContracts) == 0 {
			log.Print("held contract trading symbols: already registered, nothing to backfill")
		} else {
			log.Printf("held contract trading symbols: registered %d new (%s)",
				len(backfilledContracts),
				strings.Join(backfilledContracts, ", "),
			)
		}

		return nil
	}); migrationError != nil {
		log.Fatalf("%v", migrationError)
	}
}
