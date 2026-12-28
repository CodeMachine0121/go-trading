package contractkcandle

import (
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ContractKCandleHistorySyncRunDto embeds the spot run progress and adds position statistic
// progress, which spot runs lack.
type ContractKCandleHistorySyncRunDto struct {
	kcandle.KCandleHistorySyncRunDto
	PositionStatistic contractmarketdata.ContractPositionStatisticSyncProgressDto `json:"positionStatistic"`
}
