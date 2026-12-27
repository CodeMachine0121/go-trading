package main

import (
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/job"
)

// backgroundJobs assembles the jobs this replica runs from what the features offer.
func (features registeredFeatures) backgroundJobs(applicationConfig config.ApplicationConfig) []job.IBackgroundJob {
	// The one job the switch does not turn off: a replica serving requests is alive whether or not it does background work.
	replicaHeartbeatJob := job.NewReplicaHeartbeatJob(
		features.interruptedWork, applicationConfig.Replica.HeartbeatInterval)
	if !applicationConfig.BackgroundJobsEnabled {
		return []job.IBackgroundJob{replicaHeartbeatJob}
	}

	kCandleIngestionJob := job.NewKCandleIngestionJob(
		features.candles.Ingestion, features.jobLeadership, job.KCandleIngestionInterval)

	// Separate from the spot round so one unresponsive venue cannot hold up the other.
	contractKCandleIngestionJob := job.NewContractKCandleIngestionJob(
		features.contractCandles.Ingestion, features.jobLeadership, job.KCandleIngestionInterval)

	// Its own job so a stalled ingestion round cannot delay a market that has just opened.
	liveFollowRosterJob := job.NewLiveFollowRosterJob(
		features.follows.Spot, features.jobLeadership, job.LiveFollowRosterInterval,
		// Half the duty's safety margin, so a replica leaving duty lets go of the places, refresh included,
		// before the next replica can take the duty and the places.
		applicationConfig.JobLeadership.SafetyMargin/2)

	// One scan over stored bot state rather than a goroutine per bot, so a restart loses at most one interval.
	strategyBotScanJob := job.NewStrategyBotScanJob(
		features.bots.Rounds, applicationConfig.StrategyBot.ScanInterval)

	// On every replica, beside the scans that queue the messages.
	pendingMessageDispatchJob := job.NewPendingMessageDispatchJob(
		features.pendingMessages, applicationConfig.PendingMessage.DispatchInterval)

	// On every replica too, beside the scans that queue the orders.
	contractAutoOrderExecutionJob := job.NewContractAutoOrderExecutionJob(
		features.autoOrders, applicationConfig.AutoOrder.DispatchInterval)

	// First, so the duty is being kept fresh before any job asks about it.
	jobLeadershipLeaseJob := job.NewJobLeadershipLeaseJob(
		features.jobLeadership, applicationConfig.JobLeadership.RenewInterval)

	// On duty, so what a vanished replica left running is marked failed without waiting for a restart.
	interruptedWorkSweepJob := job.NewInterruptedWorkSweepJob(
		features.interruptedWork, features.jobLeadership, job.InterruptedWorkSweepInterval)

	// On every replica: each takes queued replays up to its own worker count.
	backtestRunWorkerJob := job.NewBacktestRunWorkerJob(
		features.backtests.Runs, applicationConfig.BacktestRun.PollInterval)

	// On duty, since clearing out ended runs needs doing once.
	backtestRunRetentionJob := job.NewBacktestRunRetentionJob(
		features.backtests.Runs, features.jobLeadership, job.BacktestRunRetentionInterval)

	// On duty only: one replica screens, so the whole system runs one screening at a time.
	symbolScreeningRunWorkerJob := job.NewSymbolScreeningRunWorkerJob(
		features.screenings.Runs, features.jobLeadership, applicationConfig.SymbolScreening.PollInterval)

	symbolScreeningRetentionJob := job.NewSymbolScreeningRetentionJob(
		features.screenings.Runs, features.jobLeadership, job.SymbolScreeningRetentionInterval)

	backgroundJobs := []job.IBackgroundJob{
		replicaHeartbeatJob, jobLeadershipLeaseJob, interruptedWorkSweepJob,
		kCandleIngestionJob, contractKCandleIngestionJob, liveFollowRosterJob, strategyBotScanJob,
		pendingMessageDispatchJob, contractAutoOrderExecutionJob, backtestRunWorkerJob, backtestRunRetentionJob,
		symbolScreeningRunWorkerJob, symbolScreeningRetentionJob,
	}

	if applicationConfig.KCandleSummaryInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewKCandleSummaryJob(
			features.summaries, features.jobLeadership, applicationConfig.KCandleSummaryInterval))
	}

	// Each contract series is its own job so a slow one cannot hold up the others; each can be switched off alone.
	contractIngestion := applicationConfig.ContractIngestion
	if contractIngestion.FundingRateIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractFundingRateIngestionJob(
			features.contractMarketData.FundingRate, features.jobLeadership, contractIngestion.FundingRateIngestionInterval))
	}
	if contractIngestion.PositionStatisticIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractPositionStatisticIngestionJob(
			features.contractMarketData.PositionStatistic, features.jobLeadership, contractIngestion.PositionStatisticIngestionInterval))
	}
	if contractIngestion.TradingSpecificationRefreshInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractTradingSpecificationRefreshJob(
			features.symbols.ContractUseCase, features.jobLeadership, contractIngestion.TradingSpecificationRefreshInterval))
	}

	// Only with account credentials; without them the round could ask nothing.
	if contractIngestion.MaintenanceMarginTierRefreshInterval > 0 && contractIngestion.HasAccountCredentials() {
		backgroundJobs = append(backgroundJobs, job.NewContractMaintenanceMarginTierRefreshJob(
			features.contractMarketData.MaintenanceMarginTier, features.jobLeadership, contractIngestion.MaintenanceMarginTierRefreshInterval))
	}

	return backgroundJobs
}
