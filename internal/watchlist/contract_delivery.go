package watchlist

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// ContractWatchlistController changes a list separate from the spot one, so the same code can be followed on both venues.
type ContractWatchlistController struct {
	contractWatchlistApplication *ContractWatchlistApplication
}

func NewContractWatchlistController(
	contractWatchlistApplication *ContractWatchlistApplication,
) *ContractWatchlistController {
	return &ContractWatchlistController{
		contractWatchlistApplication: contractWatchlistApplication,
	}
}

// AddToWatchlist handles POST /contract-watchlist; invalid names and unknown codes are the caller's to fix, while an unreachable venue means retry later.
func (contractWatchlistController *ContractWatchlistController) AddToWatchlist(
	ginContext *gin.Context,
) {
	var watchlistEntryRequest ContractWatchlistEntryRequest
	if bindError := ginContext.ShouldBindJSON(&watchlistEntryRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	addError := contractWatchlistController.contractWatchlistApplication.AddToWatchlist(
		ginContext.Request.Context(), watchlistEntryRequest.Symbol)
	if addError != nil {
		contractWatchlistController.reportWatchlistFailure(ginContext, addError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// RemoveFromWatchlist handles DELETE /contract-watchlist/:symbol.
// Removing a contract that was not followed succeeds, since the requested state holds either way.
func (contractWatchlistController *ContractWatchlistController) RemoveFromWatchlist(
	ginContext *gin.Context,
) {
	removeError := contractWatchlistController.contractWatchlistApplication.
		RemoveFromWatchlist(ginContext.Request.Context(), ginContext.Param("symbol"))
	if removeError != nil {
		contractWatchlistController.reportWatchlistFailure(ginContext, removeError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (contractWatchlistController *ContractWatchlistController) reportWatchlistFailure(
	ginContext *gin.Context, watchlistError error,
) {
	switch {
	case errors.Is(watchlistError, tradingsymbol.ErrWatchlistEntryValidation),
		errors.Is(watchlistError, tradingsymbol.ErrTradingSymbolNotInMarket):
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": watchlistError.Error()})
	case errors.Is(watchlistError, tradingsymbol.ErrMarketDataSourceUnavailable):
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": watchlistError.Error()})
	default:
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": watchlistError.Error()})
	}
}

// ContractWatchlistEntryRequest carries only the code, since this list serves a single venue.
type ContractWatchlistEntryRequest struct {
	Symbol string `json:"symbol"`
}
