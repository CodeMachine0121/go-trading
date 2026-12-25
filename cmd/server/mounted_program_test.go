package main

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/config"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
)

// mountedProgram is what the composition root hands to the rest of the program besides the routes. The use cases stand
// beside the jobs because some jobs only keep a function of theirs.
type mountedProgram struct {
	backgroundJobs []domaininterface.IBackgroundJob
	liveFollows    liveFollowApplications
	backgroundRuns backgroundRunApplications
	strategyBots   strategyBotJobApplications
	interrupted    *application.InterruptedWorkApplication
}

// mountProgram puts every route on the engine the way main does, without a database, and assembles the background jobs.
func mountProgram(t *testing.T, engine *gin.Engine) mountedProgram {
	t.Helper()
	applicationConfig := config.Load()
	liveFollows, kCandleIngestion, contractKCandleIngestion, kCandleSummary, strategyBotJobs, interruptedWork,
		contractSeries, backgroundRuns, refusal := registerRoutes(engine, nil, applicationConfig)
	require.NoError(t, refusal)

	return mountedProgram{
		backgroundJobs: backgroundJobsFor(applicationConfig, jobLeadershipApplicationFor(nil, applicationConfig),
			interruptedWork, liveFollows.spot, kCandleIngestion, contractKCandleIngestion, kCandleSummary,
			strategyBotJobs, contractSeries, backgroundRuns),
		liveFollows:    liveFollows,
		backgroundRuns: backgroundRuns,
		strategyBots:   strategyBotJobs,
		interrupted:    interruptedWork,
	}
}
