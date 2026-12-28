package contractmarketdata

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractFundingRateSettlementHandler serves /contract-funding-rate-settlements.
type ContractFundingRateSettlementHandler struct {
	contractFundingRateUseCase *ContractFundingRateUseCase
}

func NewContractFundingRateSettlementHandler(
	contractFundingRateUseCase *ContractFundingRateUseCase,
) *ContractFundingRateSettlementHandler {
	return &ContractFundingRateSettlementHandler{
		contractFundingRateUseCase: contractFundingRateUseCase,
	}
}

// ListInRange handles GET /contract-funding-rate-settlements.
func (h *ContractFundingRateSettlementHandler) ListInRange(
	ginContext *gin.Context,
) {
	startTime, err := time.Parse(time.RFC3339, ginContext.Query("startTime"))
	if err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "startTime 必須為 RFC3339 格式的時間"})

		return
	}

	endTime, err := time.Parse(time.RFC3339, ginContext.Query("endTime"))
	if err != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "endTime 必須為 RFC3339 格式的時間"})

		return
	}

	settlementDtos, err := h.contractFundingRateUseCase.
		ListSettlementsInRange(ginContext.Request.Context(), kcandle.KCandleQueryDto{
			Symbol:    ginContext.Query("symbol"),
			StartTime: startTime,
			EndTime:   endTime,
		})
	if errors.Is(err, ErrContractFundingRateSettlementValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

		return
	}
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, settlementDtos)
}
