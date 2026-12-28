package contractmarketdata

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractPositionStatisticHandler serves /contract-position-statistics.
type ContractPositionStatisticHandler struct {
	positionStatisticUseCase *ContractPositionStatisticUseCase
}

func NewContractPositionStatisticHandler(
	positionStatisticUseCase *ContractPositionStatisticUseCase,
) *ContractPositionStatisticHandler {
	return &ContractPositionStatisticHandler{positionStatisticUseCase: positionStatisticUseCase}
}

// ListInRange handles GET /contract-position-statistics.
func (h *ContractPositionStatisticHandler) ListInRange(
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

	statisticDtos, err := h.positionStatisticUseCase.
		ListInRange(ginContext.Request.Context(), kcandle.KCandleQueryDto{
			Symbol:    ginContext.Query("symbol"),
			StartTime: startTime,
			EndTime:   endTime,
		})
	if errors.Is(err, ErrContractPositionStatisticValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})

		return
	}
	if err != nil {
		ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})

		return
	}

	ginContext.JSON(http.StatusOK, statisticDtos)
}
