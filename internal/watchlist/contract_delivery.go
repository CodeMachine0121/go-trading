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
	contractWatchlistUseCase *ContractWatchlistUseCase
}

func NewContractWatchlistHandler(
	contractWatchlistUseCase *ContractWatchlistUseCase,
) *ContractWatchlistHandler {
	return &ContractWatchlistHandler{
		contractWatchlistUseCase: contractWatchlistUseCase,
	}
}

// AddToWatchlist handles POST /contract-watchlist; invalid names and unknown codes are the caller's to fix, while an
// unreachable venue means retry later.
func (h *ContractWatchlistHandler) AddToWatchlist(
	ginContext *gin.Context,
) {
	var watchlistEntryRequest ContractWatchlistEntryRequest
	if err := ginContext.ShouldBindJSON(&watchlistEntryRequest); err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(err, wiretypename.Models).Error()})

		return
	}

	err := h.contractWatchlistUseCase.AddToWatchlist(
		ginContext.Request.Context(), watchlistEntryRequest.Symbol)
	if err != nil {
		h.reportWatchlistFailure(ginContext, err)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// RemoveFromWatchlist handles DELETE /contract-watchlist/:symbol.
// Removing a contract that was not followed succeeds, since the requested state holds either way.
func (h *ContractWatchlistHandler) RemoveFromWatchlist(
	ginContext *gin.Context,
) {
	err := h.contractWatchlistUseCase.
		RemoveFromWatchlist(ginContext.Request.Context(), ginContext.Param("symbol"))
	if err != nil {
		h.reportWatchlistFailure(ginContext, err)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (h *ContractWatchlistHandler) reportWatchlistFailure(
	ginContext *gin.Context, err error,
) {
	switch {
	case errors.Is(err, tradingsymbol.ErrWatchlistEntryValidation),
		errors.Is(err, tradingsymbol.ErrTradingSymbolNotInMarket):
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	case errors.Is(err, tradingsymbol.ErrMarketDataSourceUnavailable):
		ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
	default:
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
	}
}

// ContractWatchlistEntryRequest carries only the code, since this list serves a single venue.
type ContractWatchlistEntryRequest struct {
	Symbol string `json:"symbol"`
}
