package tradingsymbol

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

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
