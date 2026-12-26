package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
)

// ContractTradingSymbolController is a listing separate from the spot one, so the same code can be followed on both venues without changing the spot listing.
type ContractTradingSymbolController struct {
	contractTradingSymbolApplication *application.ContractTradingSymbolApplication
}

func NewContractTradingSymbolController(
	contractTradingSymbolApplication *application.ContractTradingSymbolApplication,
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
