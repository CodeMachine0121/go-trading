package contractkcandle

import (
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// KCandleContractHistorySyncRunDto embeds the spot run progress and adds position statistic
// progress, which spot runs lack.
type KCandleContractHistorySyncRunDto struct {
	kcandle.KCandleHistorySyncRunDto
	PositionStatistic contractmarketdata.ContractPositionStatisticSyncProgressDto `json:"positionStatistic"`
}
