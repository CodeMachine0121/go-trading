package tradingsymbol

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// ContractTradingSymbolHandler is a listing separate from the spot one, so the same code can be followed on both venues
// without changing the spot listing.
type ContractTradingSymbolHandler struct {
	contractTradingSymbolUseCase *ContractTradingSymbolUseCase
}

func NewContractTradingSymbolHandler(
	contractTradingSymbolUseCase *ContractTradingSymbolUseCase,
) *ContractTradingSymbolHandler {
	return &ContractTradingSymbolHandler{
		contractTradingSymbolUseCase: contractTradingSymbolUseCase,
	}
}

// List handles GET /contract-trading-symbols.
func (h *ContractTradingSymbolHandler) List(
	ginContext *gin.Context,
) {
	contractTradingSymbolDtos, err := h.
		contractTradingSymbolUseCase.List(ginContext.Request.Context())
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, contractTradingSymbolDtos)
}
