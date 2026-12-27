package tradingsymbol

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// Deps is what the trading symbol feature needs of the rest of the program.
type Deps struct {
	TradingSymbols         ITradingSymbolRepository
	ContractTradingSymbols IContractTradingSymbolRepository
	HeldSymbols            IKCandleSymbolLister
	HeldContractSymbols    IContractKCandleSymbolLister
	SymbolLookup           ISymbolLookupProxy
	ContractSymbolLookup   IContractSymbolLookupProxy

	Now     func() time.Time
	Markets market.MarketCatalogDomain

	RequiresSignIn gin.HandlerFunc
}

// Feature is what the trading symbol feature offers to the others.
type Feature struct {
	UseCase         *TradingSymbolUseCase
	ContractUseCase *ContractTradingSymbolUseCase
}

// Register builds the feature once and registers its routes, which list the symbols. Changing the watchlists has routes
// of its own in another feature, since it starts the catch-up of the candles.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{
		UseCase: NewTradingSymbolUseCase(
			deps.TradingSymbols, deps.HeldSymbols, deps.SymbolLookup, deps.Now, deps.Markets),
		ContractUseCase: NewContractTradingSymbolUseCase(
			deps.ContractTradingSymbols, deps.HeldContractSymbols, deps.ContractSymbolLookup, deps.Now),
	}

	router.GET("/trading-symbols", deps.RequiresSignIn,
		NewTradingSymbolHandler(feature.UseCase).ListTradingSymbols)
	router.GET("/contract-trading-symbols", deps.RequiresSignIn,
		NewContractTradingSymbolHandler(feature.ContractUseCase).ListContractTradingSymbols)

	return feature
}

type TradingSymbolHandler struct {
	tradingSymbolUseCase *TradingSymbolUseCase
}

func NewTradingSymbolHandler(
	tradingSymbolUseCase *TradingSymbolUseCase,
) *TradingSymbolHandler {
	return &TradingSymbolHandler{tradingSymbolUseCase: tradingSymbolUseCase}
}

// ListTradingSymbols handles GET /trading-symbols.
func (tradingSymbolHandler *TradingSymbolHandler) ListTradingSymbols(ginContext *gin.Context) {
	tradingSymbolDtos, err := tradingSymbolHandler.tradingSymbolUseCase.ListTradingSymbols(ginContext.Request.Context())
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, tradingSymbolDtos)
}
