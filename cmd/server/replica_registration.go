package main

import (
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

// replicaDeps is what the replica feature needs of the rest of the program.
type replicaDeps struct {
	foundation
	candles         kcandle.Feature
	contractCandles contractkcandle.Feature
	backtests       backtest.Feature
	assistants      assistant.Feature
	screenings      symbolscreening.Feature
}

// replicaFeature is what the replica feature offers to the others.
type replicaFeature struct {
	interruptedWork *application.InterruptedWorkApplication
}

// register adds no route. It comes last, because a vanished replica may have left work of any of these features behind.
func (deps replicaDeps) register() replicaFeature {
	interruptedWorkApplication := application.NewInterruptedWorkApplication(
		service.NewReplicaPresenceService(
			deps.stored.replicaHeartbeat, deps.clock.Now,
			deps.settings.Replica.Name, deps.settings.Replica.HeartbeatInterval),
		deps.assistants.ConversationService, deps.candles.IngestionService, deps.contractCandles.IngestionService,
		deps.backtests.RunService, deps.screenings.RunService)

	return replicaFeature{
		interruptedWork: interruptedWorkApplication,
	}
}

// jobLeadershipApplicationFor decides which replica runs the once-per-system jobs.
func jobLeadershipApplicationFor(
	database *gorm.DB, applicationConfig config.ApplicationConfig,
) *application.JobLeadershipApplication {
	return application.NewJobLeadershipApplication(service.NewJobLeadershipService(
		persistence.NewJobLeadershipLeaseRepository(database),
		clock.NewSystemClockProxy().Now,
		domains.NewJobLeadershipTermDomain(
			applicationConfig.JobLeadership.LeaseDuration, applicationConfig.JobLeadership.SafetyMargin),
		applicationConfig.Replica.Name))
}
