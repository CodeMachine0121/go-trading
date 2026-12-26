package watchlist

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// Deps is what the watchlist feature needs of the rest of the program: the services that follow a symbol and those that
// catch it up.
type Deps struct {
	TradingSymbols     *tradingsymbol.TradingSymbolService
	KCandleIngestion   *kcandle.KCandleIngestionService
	ContractSymbols    *tradingsymbol.ContractTradingSymbolService
	ContractIngestion  *contractkcandle.ContractKCandleIngestionService
	FundingRates       *contractmarketdata.ContractFundingRateService
	PositionStatistics *contractmarketdata.ContractPositionStatisticService
	MarginTiers        *contractmarketdata.ContractMaintenanceMarginTierService

	RequiresSignIn gin.HandlerFunc
}

// Register registers the routes of the feature. It offers nothing to the others.
func Register(router gin.IRouter, deps Deps) {
	watchlistHandler := NewWatchlistHandler(NewWatchlistApplication(deps.TradingSymbols, deps.KCandleIngestion))
	router.POST("/watchlist", deps.RequiresSignIn, watchlistHandler.AddToWatchlist)
	router.DELETE("/watchlist/:symbol", deps.RequiresSignIn, watchlistHandler.RemoveFromWatchlist)

	contractWatchlistHandler := NewContractWatchlistHandler(NewContractWatchlistApplication(deps.ContractSymbols,
		deps.ContractIngestion, deps.FundingRates, deps.PositionStatistics, deps.MarginTiers))
	router.POST("/contract-watchlist", deps.RequiresSignIn, contractWatchlistHandler.AddToWatchlist)
	router.DELETE("/contract-watchlist/:symbol", deps.RequiresSignIn, contractWatchlistHandler.RemoveFromWatchlist)
}

type WatchlistHandler struct {
	watchlistApplication *WatchlistApplication
}

func NewWatchlistHandler(
	watchlistApplication *WatchlistApplication,
) *WatchlistHandler {
	return &WatchlistHandler{watchlistApplication: watchlistApplication}
}

// AddToWatchlist handles POST /watchlist; invalid names and unknown codes are the caller's to fix, while an unreachable market means retry later.
func (watchlistHandler *WatchlistHandler) AddToWatchlist(ginContext *gin.Context) {
	var watchlistEntryRequest WatchlistEntryRequest
	if bindError := ginContext.ShouldBindJSON(&watchlistEntryRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	addError := watchlistHandler.watchlistApplication.AddToWatchlist(
		ginContext.Request.Context(), watchlistEntryRequest.ToDto())
	if addError != nil {
		watchlistHandler.reportWatchlistFailure(ginContext, addError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// RemoveFromWatchlist handles DELETE /watchlist/:symbol.
// Removing a symbol that was not watched succeeds, since the requested state holds either way.
func (watchlistHandler *WatchlistHandler) RemoveFromWatchlist(ginContext *gin.Context) {
	removeError := watchlistHandler.watchlistApplication.RemoveFromWatchlist(
		ginContext.Request.Context(), ginContext.Param("symbol"))
	if removeError != nil {
		watchlistHandler.reportWatchlistFailure(ginContext, removeError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (watchlistHandler *WatchlistHandler) reportWatchlistFailure(
	ginContext *gin.Context, watchlistError error,
) {
	isCallersFault := errors.Is(watchlistError, tradingsymbol.ErrWatchlistEntryValidation) ||
		errors.Is(watchlistError, tradingsymbol.ErrTradingSymbolNotInMarket)
	if isCallersFault {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": watchlistError.Error()})

		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": watchlistError.Error()})
}

type WatchlistEntryRequest struct {
	Symbol string `json:"symbol"`
	Market string `json:"market"`
}

func (watchlistEntryRequest WatchlistEntryRequest) ToDto() tradingsymbol.WatchlistEntryDto {
	return tradingsymbol.WatchlistEntryDto{
		Symbol: watchlistEntryRequest.Symbol,
		Market: watchlistEntryRequest.Market,
	}
}
