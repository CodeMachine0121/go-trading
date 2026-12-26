package strategyscript

import "time"

// AvailableStrategyScriptsDto keeps own and adopted scripts as separate lists so adopted
// entries never need a script field.
type AvailableStrategyScriptsDto struct {
	// Mine are ordered by name and include the script.
	Mine []StrategyScriptDto `json:"mine"`
	// Adopted are the viewer's marketplace copies, ordered by name and without the script.
	Adopted []StrategyScriptDto `json:"adopted"`
}

// RewriteTargetDto is a strategy script or trading strategy as a rewrite of it would find it, checked but not written.
type RewriteTargetDto struct {
	ID        uint
	Name      string
	UpdatedAt time.Time
	// BotReferenceCount counts every bot using it, running or not.
	BotReferenceCount int
}

// StrategyScriptDto is the owner's view and the only shape carrying the script; others get
// PublishedStrategyScriptDto.
type StrategyScriptDto struct {
	ID uint `json:"id"`
	// IsAdoptedFromMarketplace marks a copy made on adoption, whose Script is always empty.
	IsAdoptedFromMarketplace bool   `json:"isAdoptedFromMarketplace"`
	Name                     string `json:"name"`
	// Description is empty, never absent, when unset.
	Description string `json:"description"`
	Script      string `json:"script"`
	ResultType  string `json:"resultType"`
	// MarketDataKind is kCandle or contractKCandle and decides which calculation may run it.
	MarketDataKind string `json:"marketDataKind"`
	// Usage is chart or calculation and decides where the script is offered and accepted.
	Usage     string    `json:"usage"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Published is only answered to the owner.
	Published  bool                         `json:"published"`
	Parameters []StrategyScriptParameterDto `json:"parameters"`
}

// StrategyScriptReferencesDto answers both questions a rewrite asks at once: does anything use the
// script at all, and which of the owner's own bots are running on it right now.
type StrategyScriptReferencesDto struct {
	// TotalCount counts every bot of any owner, running or not.
	TotalCount int
	// RunningBotNames holds only the script owner's running bots, since only they block the owner.
	RunningBotNames []string
}

// StrategyScriptUsageSwitchDto is one switch of a script's usage, with whatever already computes with that script.
type StrategyScriptUsageSwitchDto struct {
	ViewerID         uint
	StrategyScriptID uint
	Usage            string
	// TradingStrategyNames and ScreeningProfileNames name what computes with the script; a switch to the chart is refused while either is non-empty.
	TradingStrategyNames  []string
	ScreeningProfileNames []string
}

// StrategyScriptWriteDto serves both create (zero ID) and rewrite so one set of rules covers both.
type StrategyScriptWriteDto struct {
	ID uint
	// OwnerID is the future owner on create and the required owner on rewrite.
	OwnerID     uint
	Name        string
	Description string
	Script      string
	ResultType  string
	// MarketDataKind blank means kCandle on create and unchanged on rewrite.
	MarketDataKind string
	// Usage blank means calculation on create; a rewrite must leave it blank, since usage is switched on its own.
	Usage string
	// Parameters may be empty for scripts with no knobs.
	Parameters []StrategyScriptParameterWriteDto
}
