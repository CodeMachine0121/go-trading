package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
)

// contractMarketDataDeps is what the contract market data feature needs of the rest of the program.
type contractMarketDataDeps struct {
	foundation
	signInGuards
}

// contractMarketDataFeature is what the contract market data feature offers to the others.
type contractMarketDataFeature struct {
	fundingRate           *contractmarketdata.ContractFundingRateApplication
	positionStatistic     *contractmarketdata.ContractPositionStatisticApplication
	maintenanceMarginTier *contractmarketdata.ContractMaintenanceMarginTierApplication

	fundingRateService           *contractmarketdata.ContractFundingRateService
	positionStatisticService     *contractmarketdata.ContractPositionStatisticService
	maintenanceMarginTierService *contractmarketdata.ContractMaintenanceMarginTierService
}

func (deps contractMarketDataDeps) register(engine gin.IRouter) contractMarketDataFeature {
	contractPositionStatisticService := contractmarketdata.NewContractPositionStatisticService(
		deps.stored.contractPositionStatistic,
		deps.stored.contractTradingSymbol,
		deps.outside.contractPositionStatistic,
		deps.outside.contractPositionStatisticArchive,
		deps.clock.Now,
		deps.settings.KCandleQueryMaxResults,
	)
	contractFundingRateService := contractmarketdata.NewContractFundingRateService(
		deps.stored.contractFundingRateSettlement,
		deps.stored.contractTradingSymbol,
		deps.outside.contractFundingRate,
		deps.clock.Now,
		deps.settings.KCandleQueryMaxResults,
	)
	contractMaintenanceMarginTierService := contractmarketdata.NewContractMaintenanceMarginTierService(
		deps.stored.contractMaintenanceMarginTier,
		deps.stored.contractTradingSymbol,
		deps.outside.contractMaintenanceMarginTier,
		deps.clock.Now,
	)

	contractFundingRateApplication := contractmarketdata.NewContractFundingRateApplication(
		contractFundingRateService)
	contractPositionStatisticApplication := contractmarketdata.NewContractPositionStatisticApplication(
		contractPositionStatisticService)
	engine.GET("/contract-funding-rate-settlements", deps.requiresSignIn,
		contractmarketdata.NewContractFundingRateSettlementController(
			contractFundingRateApplication).GetSettlementsInRange)
	contractMaintenanceMarginTierApplication := contractmarketdata.NewContractMaintenanceMarginTierApplication(
		contractMaintenanceMarginTierService)
	engine.GET("/contract-maintenance-margin-tiers", deps.requiresSignIn,
		contractmarketdata.NewContractMaintenanceMarginTierController(
			contractMaintenanceMarginTierApplication).GetTiers)
	engine.GET("/contract-position-statistics", deps.requiresSignIn,
		contractmarketdata.NewContractPositionStatisticController(
			contractPositionStatisticApplication).GetStatisticsInRange)

	return contractMarketDataFeature{
		fundingRate:           contractFundingRateApplication,
		positionStatistic:     contractPositionStatisticApplication,
		maintenanceMarginTier: contractMaintenanceMarginTierApplication,

		fundingRateService:           contractFundingRateService,
		positionStatisticService:     contractPositionStatisticService,
		maintenanceMarginTierService: contractMaintenanceMarginTierService,
	}
}
