package tradingstrategy

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// TradingStrategyDto returns condition trees nested, reassembled from their stored flat rows.
type TradingStrategyDto struct {
	ID uint `json:"id"`
	// OwnerID is never serialized; rounds use it to resolve scripts as the bot's owner.
	OwnerID uint   `json:"-"`
	Name    string `json:"name"`
	// MarketDataKind is kCandle or contractKCandle.
	MarketDataKind string                           `json:"marketDataKind"`
	SignalSources  []TradingStrategySignalSourceDto `json:"signalSources"`
	BuyCondition   TradingStrategyConditionDto      `json:"buyCondition"`
	SellCondition  TradingStrategyConditionDto      `json:"sellCondition"`
	CreatedAt      time.Time                        `json:"createdAt"`
	UpdatedAt      time.Time                        `json:"updatedAt"`
}

// TradingStrategyReferencesDto reads running and all bot names together so rewrite and
// delete refusals see one consistent moment, and names tell the user which bot to deal with.
type TradingStrategyReferencesDto struct {
	TotalCount      int
	RunningBotNames []string
}

// TradingStrategyWriteDto is unvalidated input shared by create and rewrite; ID is zero on
// create and OwnerID comes from the signed-in user.
type TradingStrategyWriteDto struct {
	ID      uint
	OwnerID uint
	Name    string
	// DeclaredTradingMode is carried only to be refused: trading strategies no longer hold one.
	DeclaredTradingMode string
	// MarketDataKind blank means kCandle on create and unchanged on rewrite.
	MarketDataKind string

	SignalSources []TradingStrategySignalSourceWriteDto
	BuyCondition  TradingStrategyConditionDto
	SellCondition TradingStrategyConditionDto
}

// TradingStrategySignalSourceWriteDto Declared fields are filled by the application from the
// resolved script so the domain can validate knobs and result type up front.
type TradingStrategySignalSourceWriteDto struct {
	Label               string
	StrategyScriptID    uint
	AggregationInterval string
	ParameterValues     []strategyscript.StrategyScriptParameterValueDto
	DeclaredParameters  []strategyscript.StrategyScriptParameterWriteDto
	// DeclaredResultType must be the signal kind for a source to be usable in conditions.
	DeclaredResultType string
	// DeclaredUsage must be calculation; a chart script is never a signal source.
	DeclaredUsage          string
	DeclaredMarketDataKind string
}
