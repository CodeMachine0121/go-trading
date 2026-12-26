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
	Application         *TradingSymbolApplication
	Service             *TradingSymbolService
	ContractApplication *ContractTradingSymbolApplication
	ContractService     *ContractTradingSymbolService
}

// Register builds the feature once and registers its routes, which list the symbols. Changing the watchlists has routes
// of its own in another feature, since it starts the catch-up of the candles.
func Register(router gin.IRouter, deps Deps) Feature {
	tradingSymbolService := NewTradingSymbolService(
		deps.TradingSymbols, deps.HeldSymbols, deps.SymbolLookup, deps.Now, deps.Markets)
	contractTradingSymbolService := NewContractTradingSymbolService(
		deps.ContractTradingSymbols, deps.HeldContractSymbols, deps.ContractSymbolLookup, deps.Now)
	feature := Feature{
		Application:         NewTradingSymbolApplication(tradingSymbolService),
		Service:             tradingSymbolService,
		ContractApplication: NewContractTradingSymbolApplication(contractTradingSymbolService),
		ContractService:     contractTradingSymbolService,
	}

	router.GET("/trading-symbols", deps.RequiresSignIn,
		NewTradingSymbolHandler(feature.Application).ListTradingSymbols)
	router.GET("/contract-trading-symbols", deps.RequiresSignIn,
		NewContractTradingSymbolHandler(feature.ContractApplication).ListContractTradingSymbols)

	return feature
}

type TradingSymbolHandler struct {
	tradingSymbolApplication *TradingSymbolApplication
}

func NewTradingSymbolHandler(
	tradingSymbolApplication *TradingSymbolApplication,
) *TradingSymbolHandler {
	return &TradingSymbolHandler{tradingSymbolApplication: tradingSymbolApplication}
}

// ListTradingSymbols handles GET /trading-symbols.
func (tradingSymbolHandler *TradingSymbolHandler) ListTradingSymbols(ginContext *gin.Context) {
	tradingSymbolDtos, err := tradingSymbolHandler.tradingSymbolApplication.ListTradingSymbols(ginContext.Request.Context())
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusOK, tradingSymbolDtos)
}
