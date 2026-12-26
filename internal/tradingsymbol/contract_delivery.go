package tradingsymbol

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// ContractTradingSymbolController is a listing separate from the spot one, so the same code can be followed on both venues without changing the spot listing.
type ContractTradingSymbolController struct {
	contractTradingSymbolApplication *ContractTradingSymbolApplication
}

func NewContractTradingSymbolController(
	contractTradingSymbolApplication *ContractTradingSymbolApplication,
) *ContractTradingSymbolController {
	return &ContractTradingSymbolController{
		contractTradingSymbolApplication: contractTradingSymbolApplication,
	}
}

// ListContractTradingSymbols handles GET /contract-trading-symbols.
func (contractTradingSymbolController *ContractTradingSymbolController) ListContractTradingSymbols(
	ginContext *gin.Context,
) {
	contractTradingSymbolDtos, findError := contractTradingSymbolController.
		contractTradingSymbolApplication.ListContractTradingSymbols(ginContext.Request.Context())
	if findError != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": findError.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, contractTradingSymbolDtos)
}
