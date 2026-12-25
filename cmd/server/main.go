package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/job"
)

func main() {
	// Checked first: a script compartment serves one request and reads no settings or database.
	if len(os.Args) > 1 && os.Args[1] == script.IndicatorScriptWorkerCommand {
		os.Exit(script.NewIndicatorScriptWorker().Serve(os.Stdin, os.Stdout))
	}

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
		log.Fatalf("failed to initialize database: %v", databaseError)
	}

	engine := gin.Default()
	liveFollows, kCandleIngestionApplication, kCandleContractIngestionApplication, kCandleSummaryApplication,
		strategyBotJobs, interruptedWorkApplication,
		contractSeries, backgroundRuns, refusal := registerRoutes(engine, database, applicationConfig)
	if refusal != nil {
		log.Fatal(refusal)
	}

	// Said alive before sweeping, then whatever is still running without a live replica behind it is marked failed:
	// a crash never reaches a shutdown hook, and other replicas' work in flight is left alone. A failure is logged, not fatal.
	if beatError := interruptedWorkApplication.BeatHeartbeat(context.Background()); beatError != nil {
		log.Printf("failed to record this replica's heartbeat at startup: %v", beatError)
	}
	interrupted, sweepError := interruptedWorkApplication.FailWorkLeftByLastRun(context.Background())
	if sweepError != nil {
		log.Printf("failed to clear work interrupted by a vanished replica: %v", sweepError)
	}
	if interrupted != (dto.InterruptedWorkDto{}) {
		log.Printf("cleared work interrupted by a vanished replica: %d answer(s), %d history sync(s), "+
			"%d contract history sync(s), %d backtest run(s), %d symbol screening run(s)", interrupted.Answers,
			interrupted.HistorySyncs, interrupted.ContractHistorySyncs, interrupted.BacktestRuns,
			interrupted.SymbolScreeningRuns)
	}

	// Listened for before anything starts, so an interrupt during the startup backfill takes the
	// shutdown path and cancels in-flight calls through context instead of killing the process.
	shutdownSignalled, stopListeningForSignals := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM)

	// Only a replica that runs background jobs may hold the duty, or it would hold it while doing nothing.
	jobLeadershipApplication := jobLeadershipApplicationFor(database, applicationConfig)
	dutyHolder := jobLeadershipApplication
	if !applicationConfig.BackgroundJobsEnabled {
		dutyHolder = nil
		// Bot messages and backtest runs are queued by any replica but handled only by one running background jobs.
		log.Println("background jobs are off on this replica: it queues bot messages but sends none, " +
			"so at least one replica must run with background jobs on")
		log.Println("background jobs are off on this replica: submitted backtest runs stay queued until " +
			"a replica with background jobs on takes them; this replica will not process any")
	}

	server := newServer(applicationConfig, engine)
	server.RegisterOnShutdown(backgroundRuns.backtest.StopWaiting)
	server.RegisterOnShutdown(backgroundRuns.symbolScreening.StopWaiting)

	serveError := serve(
		shutdownSignalled,
		server,
		job.NewBackgroundJobManager(
			backgroundJobsFor(
				applicationConfig,
				jobLeadershipApplication,
				interruptedWorkApplication,
				liveFollows.spot,
				kCandleIngestionApplication,
				kCandleContractIngestionApplication,
				kCandleSummaryApplication,
				strategyBotJobs,
				contractSeries,
				backgroundRuns)),
		liveFollows.Stop,
		dutyHolder,
	)
	stopListeningForSignals()
	if serveError != nil {
		log.Fatalf("failed to serve: %v", serveError)
	}
}
