package strategybot

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotRoundDto carries each source's signal, not just the verdict, so the message
// reader can judge it.
type StrategyBotRoundDto struct {
	BotName string
	Symbol  string
	// ContractTradingMode is blank on spot bots; with MarketDataKind it decides what action
	// the message asks for.
	MarketDataKind      string
	ContractTradingMode string
	// Verdict is buy or sell; rounds with nothing to say never reach a message.
	Verdict string
	// ReferencePrice is the latest finished one-minute close, deliberately not a fill price
	// since nothing is traded and sources may use different intervals.
	ReferencePrice       decimal.Decimal
	ReferenceTime        time.Time
	HasReference         bool
	SourceSignals        []StrategyBotSourceSignalDto
	PositionPlanSettings PositionPlanSettingsDto
	// AllocationPercentage is the watched symbol's share of the plan's capital; zero leaves the capital whole.
	AllocationPercentage decimal.Decimal
	// PositionPlan is computed once by the domain and shared by the message and history so
	// they cannot disagree.
	PositionPlan    PositionPlanDto
	HasPositionPlan bool
	// JournalLinkUrl is blank unless the round suggests opening a contract position.
	JournalLinkIdentifier string
	JournalLinkUrl        string
	// ReturnsToHold makes this the one-off message saying the symbol is back to holding: no position plan, no journal
	// link.
	ReturnsToHold bool
	// RunNumber is the round's place in its bot's history, known only once the round is booked in; zero prints no
	// number.
	RunNumber int
}

// StrategyBotSourceSignalDto is what one signal source said in a round, before the condition combined them.
type StrategyBotSourceSignalDto struct {
	Label               string
	AggregationInterval string
	Signal              string
}

// StrategyBotRoundOutcomeDto is one round of a bot: what it came to on each watched symbol that took part, in the bot's
// order.
type StrategyBotRoundOutcomeDto struct {
	WatchedSymbolOutcomes []StrategyBotWatchedSymbolRoundOutcomeDto
}

// StrategyBotRunRecordDto result is limited to three words; conflicts and closed markets are
// reported by the bot's own state.
type StrategyBotRunRecordDto struct {
	RunNumber int       `json:"runNumber"`
	Symbol    string    `json:"symbol"`
	RanAt     time.Time `json:"ranAt"`
	Result    string    `json:"result"`
	// Suggested prices are pointers omitted when nothing was suggested, since zero is a
	// legitimate stop-loss price.
	SuggestedStake           *decimal.Decimal `json:"suggestedStake,omitempty"`
	SuggestedStopLossPrice   *decimal.Decimal `json:"suggestedStopLossPrice,omitempty"`
	SuggestedTakeProfitPrice *decimal.Decimal `json:"suggestedTakeProfitPrice,omitempty"`
	// SuggestedDirection, SuggestedLeverage and SuggestedNotional appear only on contract
	// rounds that suggested something.
	SuggestedDirection string           `json:"suggestedDirection,omitempty"`
	SuggestedLeverage  *decimal.Decimal `json:"suggestedLeverage,omitempty"`
	SuggestedNotional  *decimal.Decimal `json:"suggestedNotional,omitempty"`
	// AutoOrder appears only on rounds that queued an auto order.
	AutoOrder *autoorder.ContractAutoOrderResultDto `json:"autoOrder,omitempty"`
}

// StrategyBotRunRecordWriteDto is one symbol's result in one round, kept for the bot's history.
type StrategyBotRunRecordWriteDto struct {
	StrategyBotID uint
	Symbol        string
	RanAt         time.Time
	// Result is buy, sell, hold or conflict.
	Result string
	// PositionPlan is stored as absent rather than zeroes when HasPositionPlan is false.
	PositionPlan    PositionPlanDto
	HasPositionPlan bool
	// ReferencePrice is set only for contract rounds that offered a journal link.
	ReferencePrice        decimal.NullDecimal
	JournalLinkIdentifier string
}

// StrategyBotReferencePriceDto is the newest finished one-minute close a round goes by; not Known means it could not be
// read.
type StrategyBotReferencePriceDto struct {
	Price   decimal.Decimal
	Time    time.Time
	IsKnown bool
}

// StrategyBotRulesDto is what a whole round goes by: the trading strategy, and the script each of its signal sources
// runs, in the sources' order.
type StrategyBotRulesDto struct {
	TradingStrategy tradingstrategy.TradingStrategyDto
	Scripts         []strategyscript.RunnableStrategyScriptDto
}
