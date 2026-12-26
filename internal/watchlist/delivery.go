package watchlist

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type WatchlistController struct {
	watchlistApplication *WatchlistApplication
}

func NewWatchlistController(
	watchlistApplication *WatchlistApplication,
) *WatchlistController {
	return &WatchlistController{watchlistApplication: watchlistApplication}
}

// AddToWatchlist handles POST /watchlist; invalid names and unknown codes are the caller's to fix, while an unreachable market means retry later.
func (watchlistController *WatchlistController) AddToWatchlist(ginContext *gin.Context) {
	var watchlistEntryRequest WatchlistEntryRequest
	if bindError := ginContext.ShouldBindJSON(&watchlistEntryRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})

		return
	}

	addError := watchlistController.watchlistApplication.AddToWatchlist(
		ginContext.Request.Context(), watchlistEntryRequest.ToDto())
	if addError != nil {
		watchlistController.reportWatchlistFailure(ginContext, addError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

// RemoveFromWatchlist handles DELETE /watchlist/:symbol.
// Removing a symbol that was not watched succeeds, since the requested state holds either way.
func (watchlistController *WatchlistController) RemoveFromWatchlist(ginContext *gin.Context) {
	removeError := watchlistController.watchlistApplication.RemoveFromWatchlist(
		ginContext.Request.Context(), ginContext.Param("symbol"))
	if removeError != nil {
		watchlistController.reportWatchlistFailure(ginContext, removeError)

		return
	}

	ginContext.Status(http.StatusNoContent)
}

func (watchlistController *WatchlistController) reportWatchlistFailure(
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
