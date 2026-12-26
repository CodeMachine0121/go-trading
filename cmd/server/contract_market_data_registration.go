package main

import (
	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

// contractMarketDataDeps is what the contract market data feature needs of the rest of the program.
type contractMarketDataDeps struct {
	foundation
	signInGuards
}

// contractMarketDataFeature is what the contract market data feature offers to the others.
type contractMarketDataFeature struct {
	fundingRate           *application.ContractFundingRateApplication
	positionStatistic     *application.ContractPositionStatisticApplication
	maintenanceMarginTier *application.ContractMaintenanceMarginTierApplication

	fundingRateService           *service.ContractFundingRateService
	positionStatisticService     *service.ContractPositionStatisticService
	maintenanceMarginTierService *service.ContractMaintenanceMarginTierService
}

func (deps contractMarketDataDeps) register(engine gin.IRouter) contractMarketDataFeature {
	contractPositionStatisticService := service.NewContractPositionStatisticService(
		deps.stored.contractPositionStatistic,
		deps.stored.contractTradingSymbol,
		deps.outside.contractPositionStatistic,
		deps.outside.contractPositionStatisticArchive,
		deps.clock.Now,
		deps.settings.KCandleQueryMaxResults,
	)
	contractFundingRateService := service.NewContractFundingRateService(
		deps.stored.contractFundingRateSettlement,
		deps.stored.contractTradingSymbol,
		deps.outside.contractFundingRate,
		deps.clock.Now,
		deps.settings.KCandleQueryMaxResults,
	)
	contractMaintenanceMarginTierService := service.NewContractMaintenanceMarginTierService(
		deps.stored.contractMaintenanceMarginTier,
		deps.stored.contractTradingSymbol,
		deps.outside.contractMaintenanceMarginTier,
		deps.clock.Now,
	)

	contractFundingRateApplication := application.NewContractFundingRateApplication(
		contractFundingRateService)
	contractPositionStatisticApplication := application.NewContractPositionStatisticApplication(
		contractPositionStatisticService)
	engine.GET("/contract-funding-rate-settlements", deps.requiresSignIn,
		controller.NewContractFundingRateSettlementController(
			contractFundingRateApplication).GetSettlementsInRange)
	contractMaintenanceMarginTierApplication := application.NewContractMaintenanceMarginTierApplication(
		contractMaintenanceMarginTierService)
	engine.GET("/contract-maintenance-margin-tiers", deps.requiresSignIn,
		controller.NewContractMaintenanceMarginTierController(
			contractMaintenanceMarginTierApplication).GetTiers)
	engine.GET("/contract-position-statistics", deps.requiresSignIn,
		controller.NewContractPositionStatisticController(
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
