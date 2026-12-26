package main

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/config"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

// mountedProgram is what the composition root hands to the rest of the program besides the routes. The use cases stand
// beside the jobs because some jobs only keep a function of theirs.
type mountedProgram struct {
	backgroundJobs  []domaininterface.IBackgroundJob
	liveFollows     livefollow.Feature
	backtestRuns    *backtest.BacktestRunApplication
	screenings      *symbolscreening.SymbolScreeningApplication
	botRounds       *strategybot.StrategyBotRunApplication
	pendingMessages *pendingmessage.PendingMessageDispatchApplication
	autoOrders      *autoorder.ContractAutoOrderExecutionApplication
	interrupted     *application.InterruptedWorkApplication
}

// mountProgram puts every route on the engine the way main does, without a database, and assembles the background jobs.
func mountProgram(t *testing.T, engine *gin.Engine) mountedProgram {
	t.Helper()
	applicationConfig := config.Load()
	features, refusal := registerRoutes(engine, nil, applicationConfig)
	require.NoError(t, refusal)

	return mountedProgram{
		backgroundJobs: backgroundJobsFor(
			applicationConfig, jobLeadershipApplicationFor(nil, applicationConfig), features),
		liveFollows:     features.follows,
		backtestRuns:    features.backtests.Runs,
		screenings:      features.screenings.application,
		botRounds:       features.bots.Rounds,
		pendingMessages: features.pendingMessages.dispatch,
		autoOrders:      features.autoOrders.contractExecution,
		interrupted:     features.replicas.interruptedWork,
	}
}
