package contractmarketdata

import (
	"time"

	"github.com/gin-gonic/gin"
)

// Deps is what the contract market data feature needs of the rest of the program.
type Deps struct {
	FundingRateSettlements   IContractFundingRateSettlementRepository
	PositionStatistics       IContractPositionStatisticRepository
	MaintenanceMarginTiers   IContractMaintenanceMarginTierRepository
	ContractTradingSymbols   IContractTradingSymbolReader
	FundingRateSource        IContractFundingRateProxy
	PositionStatisticSource  IContractPositionStatisticProxy
	PositionStatisticArchive IContractPositionStatisticArchiveProxy
	MaintenanceMarginSource  IContractMaintenanceMarginTierProxy

	Now             func() time.Time
	QueryMaxResults int

	RequiresSignIn gin.HandlerFunc
}

// Feature is what the contract market data feature offers to the others.
type Feature struct {
	FundingRate           *ContractFundingRateApplication
	PositionStatistic     *ContractPositionStatisticApplication
	MaintenanceMarginTier *ContractMaintenanceMarginTierApplication

	FundingRateService           *ContractFundingRateService
	PositionStatisticService     *ContractPositionStatisticService
	MaintenanceMarginTierService *ContractMaintenanceMarginTierService
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	fundingRateService := NewContractFundingRateService(deps.FundingRateSettlements, deps.ContractTradingSymbols,
		deps.FundingRateSource, deps.Now, deps.QueryMaxResults)
	positionStatisticService := NewContractPositionStatisticService(deps.PositionStatistics, deps.ContractTradingSymbols,
		deps.PositionStatisticSource, deps.PositionStatisticArchive, deps.Now, deps.QueryMaxResults)
	maintenanceMarginTierService := NewContractMaintenanceMarginTierService(deps.MaintenanceMarginTiers,
		deps.ContractTradingSymbols, deps.MaintenanceMarginSource, deps.Now)
	feature := Feature{
		FundingRate:           NewContractFundingRateApplication(fundingRateService),
		PositionStatistic:     NewContractPositionStatisticApplication(positionStatisticService),
		MaintenanceMarginTier: NewContractMaintenanceMarginTierApplication(maintenanceMarginTierService),

		FundingRateService:           fundingRateService,
		PositionStatisticService:     positionStatisticService,
		MaintenanceMarginTierService: maintenanceMarginTierService,
	}

	router.GET("/contract-funding-rate-settlements", deps.RequiresSignIn,
		NewContractFundingRateSettlementHandler(feature.FundingRate).GetSettlementsInRange)
	router.GET("/contract-maintenance-margin-tiers", deps.RequiresSignIn,
		NewContractMaintenanceMarginTierHandler(feature.MaintenanceMarginTier).GetTiers)
	router.GET("/contract-position-statistics", deps.RequiresSignIn,
		NewContractPositionStatisticHandler(feature.PositionStatistic).GetStatisticsInRange)

	return feature
}
