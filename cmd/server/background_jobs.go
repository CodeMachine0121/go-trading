package main

import (
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/job"
)

// backgroundJobs assembles the jobs this replica runs from what the features offer.
func (r registeredFeatures) backgroundJobs(applicationConfig config.ApplicationConfig) []job.IBackgroundJob {
	// The one job the switch does not turn off: a replica serving requests is alive whether or not it does background
	// work.
	replicaHeartbeatJob := job.NewReplicaHeartbeatJob(
		r.interruptedWork, applicationConfig.Replica.HeartbeatInterval)
	if !applicationConfig.BackgroundJobsEnabled {
		return []job.IBackgroundJob{replicaHeartbeatJob}
	}

	kCandleIngestionJob := job.NewKCandleIngestionJob(
		r.candles.Ingestion, r.jobLeadership, job.KCandleIngestionInterval)

	// Separate from the spot round so one unresponsive venue cannot hold up the other.
	contractKCandleIngestionJob := job.NewContractKCandleIngestionJob(
		r.contractCandles.Ingestion, r.jobLeadership, job.KCandleIngestionInterval)

	// Its own job so a stalled ingestion round cannot delay a market that has just opened.
	liveFollowRosterJob := job.NewLiveFollowRosterJob(
		r.follows.Spot, r.jobLeadership, job.LiveFollowRosterInterval,
		// Half the duty's safety margin, so a replica leaving duty lets go of the places, refresh included,
		// before the next replica can take the duty and the places.
		applicationConfig.JobLeadership.SafetyMargin/2)

	// One scan over stored bot state rather than a goroutine per bot, so a restart loses at most one interval.
	strategyBotScanJob := job.NewStrategyBotScanJob(
		r.bots.Rounds, applicationConfig.StrategyBot.ScanInterval)

	// On every replica, beside the scans that queue the messages.
	pendingMessageDispatchJob := job.NewPendingMessageDispatchJob(
		r.pendingMessages, applicationConfig.PendingMessage.DispatchInterval)

	// On every replica too, beside the scans that queue the orders.
	contractAutoOrderExecutionJob := job.NewContractAutoOrderExecutionJob(
		r.autoOrders, applicationConfig.AutoOrder.DispatchInterval)

	// First, so the duty is being kept fresh before any job asks about it.
	jobLeadershipLeaseJob := job.NewJobLeadershipLeaseJob(
		r.jobLeadership, applicationConfig.JobLeadership.RenewInterval)

	// On duty, so what a vanished replica left running is marked failed without waiting for a restart.
	interruptedWorkSweepJob := job.NewInterruptedWorkSweepJob(
		r.interruptedWork, r.jobLeadership, job.InterruptedWorkSweepInterval)

	// On every replica: each takes queued replays up to its own worker count.
	backtestRunWorkerJob := job.NewBacktestRunWorkerJob(
		r.backtests.Runs, applicationConfig.BacktestRun.PollInterval)

	// On duty, since clearing out ended runs needs doing once.
	backtestRunRetentionJob := job.NewBacktestRunRetentionJob(
		r.backtests.Runs, r.jobLeadership, job.BacktestRunRetentionInterval)

	// On duty only: one replica screens, so the whole system runs one screening at a time.
	symbolScreeningRunWorkerJob := job.NewSymbolScreeningRunWorkerJob(
		r.screenings.Runs, r.jobLeadership, applicationConfig.SymbolScreening.PollInterval)

	symbolScreeningRetentionJob := job.NewSymbolScreeningRetentionJob(
		r.screenings.Runs, r.jobLeadership, job.SymbolScreeningRetentionInterval)

	backgroundJobs := []job.IBackgroundJob{
		replicaHeartbeatJob, jobLeadershipLeaseJob, interruptedWorkSweepJob,
		kCandleIngestionJob, contractKCandleIngestionJob, liveFollowRosterJob, strategyBotScanJob,
		pendingMessageDispatchJob, contractAutoOrderExecutionJob, backtestRunWorkerJob, backtestRunRetentionJob,
		symbolScreeningRunWorkerJob, symbolScreeningRetentionJob,
	}

	if applicationConfig.KCandleSummaryInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewKCandleSummaryJob(
			r.summaries, r.jobLeadership, applicationConfig.KCandleSummaryInterval))
	}

	// Each contract series is its own job so a slow one cannot hold up the others; each can be switched off alone.
	contractIngestion := applicationConfig.ContractIngestion
	if contractIngestion.FundingRateIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractFundingRateIngestionJob(
			r.contractMarketData.FundingRate, r.jobLeadership, contractIngestion.FundingRateIngestionInterval))
	}
	if contractIngestion.PositionStatisticIngestionInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractPositionStatisticIngestionJob(
			r.contractMarketData.PositionStatistic, r.jobLeadership, contractIngestion.PositionStatisticIngestionInterval))
	}
	if contractIngestion.TradingSpecificationRefreshInterval > 0 {
		backgroundJobs = append(backgroundJobs, job.NewContractTradingSpecificationRefreshJob(
			r.symbols.ContractUseCase, r.jobLeadership, contractIngestion.TradingSpecificationRefreshInterval))
	}

	// Only with account credentials; without them the round could ask nothing.
	if contractIngestion.MaintenanceMarginTierRefreshInterval > 0 && contractIngestion.HasAccountCredentials() {
		backgroundJobs = append(backgroundJobs, job.NewContractMaintenanceMarginTierRefreshJob(
			r.contractMarketData.MaintenanceMarginTier, r.jobLeadership, contractIngestion.MaintenanceMarginTierRefreshInterval))
	}

	return backgroundJobs
}
