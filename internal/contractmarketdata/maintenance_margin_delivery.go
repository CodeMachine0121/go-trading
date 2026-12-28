package contractmarketdata

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// ContractMaintenanceMarginTierHandler serves /contract-maintenance-margin-tiers.
type ContractMaintenanceMarginTierHandler struct {
	tierUseCase *ContractMaintenanceMarginTierUseCase
}

func NewContractMaintenanceMarginTierHandler(
	tierUseCase *ContractMaintenanceMarginTierUseCase,
) *ContractMaintenanceMarginTierHandler {
	return &ContractMaintenanceMarginTierHandler{tierUseCase: tierUseCase}
}

// List handles GET /contract-maintenance-margin-tiers.
func (h *ContractMaintenanceMarginTierHandler) List(ginContext *gin.Context) {
	tierDtos, err := h.tierUseCase.List(
		ginContext.Request.Context(), ginContext.Query("symbol"))
	if errors.Is(err, ErrContractMaintenanceMarginTierValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

		return
	}
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, tierDtos)
}
