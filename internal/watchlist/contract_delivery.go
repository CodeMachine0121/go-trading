package watchlist

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// ContractWatchlistHandler changes a list separate from the spot one, so the same code can be followed on both venues.
type ContractWatchlistHandler struct {
	contractWatchlistApplication *ContractWatchlistApplication
}

func NewContractWatchlistHandler(
	contractWatchlistApplication *ContractWatchlistApplication,
) *ContractWatchlistHandler {
	return &ContractWatchlistHandler{
		contractWatchlistApplication: contractWatchlistApplication,
	}
}

// AddToWatchlist handles POST /contract-watchlist; invalid names and unknown codes are the caller's to fix, while an unreachable venue means retry later.
func (contractWatchlistHandler *ContractWatchlistHandler) AddToWatchlist(
	ginContext *gin.Context,
) {
	var watchlistEntryRequest ContractWatchlistEntryRequest
	if bindError := ginContext.ShouldBindJSON(&watchlistEntryRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	addError := contractWatchlistHandler.contractWatchlistApplication.AddToWatchlist(
		ginContext.Request.Context(), watchlistEntryRequest.Symbol)
	if addError != nil {
		contractWatchlistHandler.reportWatchlistFailure(ginContext, addError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// RemoveFromWatchlist handles DELETE /contract-watchlist/:symbol.
// Removing a contract that was not followed succeeds, since the requested state holds either way.
func (contractWatchlistHandler *ContractWatchlistHandler) RemoveFromWatchlist(
	ginContext *gin.Context,
) {
	removeError := contractWatchlistHandler.contractWatchlistApplication.
		RemoveFromWatchlist(ginContext.Request.Context(), ginContext.Param("symbol"))
	if removeError != nil {
		contractWatchlistHandler.reportWatchlistFailure(ginContext, removeError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (contractWatchlistHandler *ContractWatchlistHandler) reportWatchlistFailure(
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
