package main

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/config"
)

func TestRegisteredFeatures_BackgroundJobsRespectsTheSwitch(t *testing.T) {
	testCases := []struct {
		name             string
		switchValue      string
		expectedJobCount int
	}{
		{name: "switched off leaves only the heartbeat, since the replica still serves", switchValue: "false", expectedJobCount: 1},
		{
			name:        "switched on assembles the work the system does on its own",
			switchValue: "true", expectedJobCount: 17,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("BACKGROUND_JOBS_ENABLED", testCase.switchValue)

			backgroundJobs := registeredFeatures{}.backgroundJobs(config.Load())

			assert.Len(t, backgroundJobs, testCase.expectedJobCount)
		})
	}
}

func TestRegisteredFeatures_BackgroundJobsLeavesOutARoundSwitchedOff(t *testing.T) {
	testCases := []struct {
		name             string
		switchedOff      string
		expectedJobCount int
	}{
		{name: "資金費率", switchedOff: "CONTRACT_FUNDING_RATE_INGESTION_INTERVAL_MINUTES", expectedJobCount: 16},
		{name: "持倉統計", switchedOff: "CONTRACT_POSITION_STATISTIC_INGESTION_INTERVAL_MINUTES", expectedJobCount: 16},
		{name: "交易規格", switchedOff: "CONTRACT_TRADING_SPECIFICATION_REFRESH_INTERVAL_HOURS", expectedJobCount: 16},
		{name: "留存彙總", switchedOff: "KCANDLE_SUMMARY_INTERVAL_MINUTES", expectedJobCount: 16},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("BACKGROUND_JOBS_ENABLED", "true")
			t.Setenv(testCase.switchedOff, "0")

			backgroundJobs := registeredFeatures{}.backgroundJobs(config.Load())

			assert.Len(t, backgroundJobs, testCase.expectedJobCount)
		})
	}
}

func TestRegisteredFeatures_BackgroundJobsRefreshesTheMaintenanceMarginLadderOnlyWithAnAccount(t *testing.T) {
	testCases := []struct {
		name             string
		apiKey           string
		apiSecret        string
		interval         string
		expectedJobCount int
	}{
		{name: "沒有帳戶金鑰", expectedJobCount: 17},
		{name: "只有一半的金鑰", apiKey: "key", expectedJobCount: 17},
		{name: "有帳戶金鑰", apiKey: "key", apiSecret: "secret", expectedJobCount: 18},
		{name: "有金鑰但停用", apiKey: "key", apiSecret: "secret", interval: "0", expectedJobCount: 17},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("BACKGROUND_JOBS_ENABLED", "true")
			t.Setenv("CONTRACT_ACCOUNT_API_KEY", testCase.apiKey)
			t.Setenv("CONTRACT_ACCOUNT_API_SECRET", testCase.apiSecret)
			t.Setenv("CONTRACT_MAINTENANCE_MARGIN_TIER_REFRESH_INTERVAL_HOURS", testCase.interval)

			backgroundJobs := registeredFeatures{}.backgroundJobs(config.Load())

			assert.Len(t, backgroundJobs, testCase.expectedJobCount)
		})
	}
}

func TestRegisterFeatures_JobLeadershipStartsOffDuty(t *testing.T) {
	features, refusal := registerFeatures(gin.New(), nil, config.Load())
	require.NoError(t, refusal)

	assert.False(t, features.jobLeadership.IsLeader(), "a replica is on duty only once it has taken the lease")
}
