package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// ContractReplayBarsVo is what a contract replay reads: the account's view of the bars, the script's view of the same
// bars, and what coarser sources merge again.
type ContractReplayBarsVo struct {
	Alignment   indicator.ContractKCandleAlignmentDomain
	ScriptBars  []contractkcandle.ContractKCandleVo
	Settlements []contractmarketdata.ContractFundingRateSettlement
	// Statistics and ContractKCandles are empty for market data the caller prepared, which no trading strategy replays.
	Statistics       []contractmarketdata.ContractPositionStatistic
	ContractKCandles []contractkcandle.ContractKCandle
}
