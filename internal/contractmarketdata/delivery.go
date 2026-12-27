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
	FundingRate           *ContractFundingRateUseCase
	PositionStatistic     *ContractPositionStatisticUseCase
	MaintenanceMarginTier *ContractMaintenanceMarginTierUseCase
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{
		FundingRate: NewContractFundingRateUseCase(deps.FundingRateSettlements, deps.ContractTradingSymbols,
			deps.FundingRateSource, deps.Now, deps.QueryMaxResults),
		PositionStatistic: NewContractPositionStatisticUseCase(deps.PositionStatistics, deps.ContractTradingSymbols,
			deps.PositionStatisticSource, deps.PositionStatisticArchive, deps.Now, deps.QueryMaxResults),
		MaintenanceMarginTier: NewContractMaintenanceMarginTierUseCase(deps.MaintenanceMarginTiers,
			deps.ContractTradingSymbols, deps.MaintenanceMarginSource, deps.Now),
	}

	router.GET("/contract-funding-rate-settlements", deps.RequiresSignIn,
		NewContractFundingRateSettlementHandler(feature.FundingRate).GetSettlementsInRange)
	router.GET("/contract-maintenance-margin-tiers", deps.RequiresSignIn,
		NewContractMaintenanceMarginTierHandler(feature.MaintenanceMarginTier).GetTiers)
	router.GET("/contract-position-statistics", deps.RequiresSignIn,
		NewContractPositionStatisticHandler(feature.PositionStatistic).GetStatisticsInRange)

	return feature
}
