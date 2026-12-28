package assistant

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// Deps is what the assistant feature needs of the rest of the program.
type Deps struct {
	Conversations    IConversationRepository
	PendingRevisions IAssistantPendingRevisionRepository
	CreatedSubjects  IAssistantCreatedSubjectRepository
	Assistant        IAssistantProxy

	// The assistant reads and writes through the use cases a person does.
	TradingSymbols           *tradingsymbol.TradingSymbolUseCase
	KCandles                 *kcandle.KCandleUseCase
	Indicators               *indicator.IndicatorCalculationUseCase
	StrategyScripts          *strategyscript.StrategyScriptUseCase
	StrategyScriptAccess     *strategyscript.StrategyScriptAccessUseCase
	TradingStrategies        *tradingstrategy.TradingStrategyUseCase
	TradingStrategyBacktests *backtest.TradingStrategyBacktestUseCase
	ChartDrawings            *chartdrawing.ChartDrawingUseCase

	Now                 func() time.Time
	CandleLimit         int
	ChartDrawingLimits  chartdrawing.ChartDrawingLimitsVo
	RecentMessageLimit  int
	QueryLimit          int
	DailyUsageAllowance int
	AnswerLengthLimit   int
	// ReplicaName marks the answers this replica writes.
	ReplicaName string

	RequiresSignIn gin.HandlerFunc
}

// Feature is what the assistant feature offers to the others.
type Feature struct {
	// ConversationUseCase is the one the routes use: what a vanished replica left unanswered is failed through it.
	ConversationUseCase *AssistantConversationUseCase
}

// Register builds the feature once and registers its routes.
func Register(router gin.IRouter, deps Deps) Feature {
	// Rewrites of what a person already has wait for their confirmation; each applier carries out one kind.
	assistantRevisionUseCase := NewAssistantRevisionUseCase(
		deps.PendingRevisions,
		deps.CreatedSubjects,
		[]IAssistantRevisionApplier{
			NewStrategyScriptRevisionApplier(deps.StrategyScripts),
			NewTradingStrategyRevisionApplier(deps.TradingStrategies),
		},
		deps.Now,
	)

	feature := Feature{ConversationUseCase: NewAssistantConversationUseCase(
		deps.Conversations,
		deps.Assistant,
		deps.queriesOffered(assistantRevisionUseCase),
		deps.Now,
		deps.RecentMessageLimit,
		deps.QueryLimit,
		deps.DailyUsageAllowance,
		deps.AnswerLengthLimit,
		deps.ReplicaName,
	)}

	assistantConversationHandler := NewAssistantConversationHandler(feature.ConversationUseCase)
	// Behind sign-in because the assistant acts as the caller, so every script it saves has an owner.
	router.POST("/chat", deps.RequiresSignIn, assistantConversationHandler.Ask)
	router.GET("/chat/conversations", deps.RequiresSignIn, assistantConversationHandler.List)
	router.GET("/chat/conversations/:id", deps.RequiresSignIn, assistantConversationHandler.Get)

	assistantPendingRevisionHandler := NewAssistantPendingRevisionHandler(assistantRevisionUseCase)
	router.POST("/chat/pending-revisions/:id/confirm", deps.RequiresSignIn,
		assistantPendingRevisionHandler.Confirm)
	router.POST("/chat/pending-revisions/:id/reject", deps.RequiresSignIn,
		assistantPendingRevisionHandler.Reject)

	return feature
}

// queriesOffered is the complete list of what the assistant may do; deleting scripts and strategies and bot
// control are absent by design (removing chart drawings reaches only the assistant's own), and each query calls the
// same use case a person does.
func (d Deps) queriesOffered(assistantRevisionUseCase *AssistantRevisionUseCase) []IAssistantQuery {
	return []IAssistantQuery{
		NewTradingSymbolListAssistantQuery(d.TradingSymbols),
		NewKCandleSeriesAssistantQuery(d.KCandles, d.CandleLimit),
		NewKCandleRangeAssistantQuery(d.KCandles, d.CandleLimit),
		NewIndicatorCalculationAssistantQuery(d.Indicators),
		NewStrategyScriptListAssistantQuery(d.StrategyScripts),
		NewStrategyScriptGetAssistantQuery(d.StrategyScriptAccess),
		NewStrategyScriptCreateAssistantQuery(d.StrategyScripts, assistantRevisionUseCase),
		NewStrategyScriptUpdateAssistantQuery(assistantRevisionUseCase),
		NewTradingStrategyListAssistantQuery(d.TradingStrategies),
		NewTradingStrategyGetAssistantQuery(d.TradingStrategies),
		NewTradingStrategyCreateAssistantQuery(d.TradingStrategies, assistantRevisionUseCase),
		NewTradingStrategyUpdateAssistantQuery(assistantRevisionUseCase),
		NewTradingStrategyBacktestAssistantQuery(d.TradingStrategyBacktests),
		NewChartDrawingCreateAssistantQuery(d.ChartDrawings, d.ChartDrawingLimits),
		NewChartDrawingListAssistantQuery(d.ChartDrawings),
		NewChartDrawingRemoveAssistantQuery(d.ChartDrawings),
	}
}

// AssistantAskRequest names its conversation in the body because omitting it, the common case, starts a new one.
type AssistantAskRequest struct {
	ConversationID uint   `json:"conversationId"`
	Question       string `json:"question"`
}

// ToAskDto takes the asker from the argument, never the body, so a caller cannot ask as someone else.
func (a AssistantAskRequest) ToAskDto(viewerID uint) AssistantAskDto {
	return AssistantAskDto{
		ConversationID: a.ConversationID,
		Question:       a.Question,
		ViewerID:       viewerID,
	}
}
