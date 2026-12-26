package contractmarketdata

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type ContractMaintenanceMarginTierHandler struct {
	tierApplication *ContractMaintenanceMarginTierApplication
}

func NewContractMaintenanceMarginTierHandler(
	tierApplication *ContractMaintenanceMarginTierApplication,
) *ContractMaintenanceMarginTierHandler {
	return &ContractMaintenanceMarginTierHandler{tierApplication: tierApplication}
}

// GetTiers handles GET /contract-maintenance-margin-tiers.
func (tierHandler *ContractMaintenanceMarginTierHandler) GetTiers(ginContext *gin.Context) {
	tierDtos, findError := tierHandler.tierApplication.GetTiers(
		ginContext.Request.Context(), ginContext.Query("symbol"))
	if errors.Is(findError, ErrContractMaintenanceMarginTierValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": findError.Error()})

		return
	}
	if findError != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": findError.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, tierDtos)
}
