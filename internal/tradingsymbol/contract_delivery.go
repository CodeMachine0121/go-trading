package tradingsymbol

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// ContractTradingSymbolHandler is a listing separate from the spot one, so the same code can be followed on both venues without changing the spot listing.
type ContractTradingSymbolHandler struct {
	contractTradingSymbolApplication *ContractTradingSymbolApplication
}

func NewContractTradingSymbolHandler(
	contractTradingSymbolApplication *ContractTradingSymbolApplication,
) *ContractTradingSymbolHandler {
	return &ContractTradingSymbolHandler{
		contractTradingSymbolApplication: contractTradingSymbolApplication,
	}
}

// ListContractTradingSymbols handles GET /contract-trading-symbols.
func (contractTradingSymbolHandler *ContractTradingSymbolHandler) ListContractTradingSymbols(
	ginContext *gin.Context,
) {
	contractTradingSymbolDtos, findError := contractTradingSymbolHandler.
		contractTradingSymbolApplication.ListContractTradingSymbols(ginContext.Request.Context())
	if findError != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": findError.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, contractTradingSymbolDtos)
}
