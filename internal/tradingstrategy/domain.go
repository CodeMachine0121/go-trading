package tradingstrategy

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrTradingStrategyValidation is one sentinel for every rule; the wrapped message says
// which rule failed.
var ErrTradingStrategyValidation = errors.New("trading strategy validation failed")

// ErrTradingStrategyNotFound covers both missing and not-owned so identifiers cannot be probed.
var ErrTradingStrategyNotFound = errors.New("trading strategy not found")

func TradingStrategyNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的交易策略", ErrTradingStrategyNotFound, id)
}

// ErrTradingStrategyNameConflict applies only within one owner's trading strategies.
var ErrTradingStrategyNameConflict = errors.New("trading strategy name already in use")

// ErrTradingStrategyBotRunning refuses rewrites while a bot is running so each round has an
// unambiguous rule version.
var ErrTradingStrategyBotRunning = errors.New("a bot following this trading strategy is running")

func TradingStrategyBotRunning(runningBotNames []string) error {
	return fmt.Errorf(
		"%w: 這幾台機器人正在用它跑：%s，請先停止它們",
		ErrTradingStrategyBotRunning, strings.Join(runningBotNames, "、"))
}

// ErrTradingStrategyInUse refuses deletes while any bot, running or not, still follows these rules.
var ErrTradingStrategyInUse = errors.New("trading strategy is still in use")

func TradingStrategyInUse(botCount int) error {
	return fmt.Errorf(
		"%w: 還有 %d 台機器人正在用它，請先改掉或刪掉那幾台", ErrTradingStrategyInUse, botCount)
}

// tradingStrategyNameMaxLength matches the strategy script and bot name limits and applies
// after trimming.
const tradingStrategyNameMaxLength = 128

// TradingStrategyDomain settles sources before conditions because conditions may only name
// labels the sources declared.
type TradingStrategyDomain struct {
	id      uint
	ownerID uint
	name    string
	// marketDataKind also carries the trading mode for contract trading strategies.
	marketDataKind market.MarketDataKindDomain
	signalSources  TradingStrategySignalSourcesDomain
	buyCondition   TradingStrategyConditionDomain
	sellCondition  TradingStrategyConditionDomain
}

func NewTradingStrategyDomain(writeDto TradingStrategyWriteDto) (TradingStrategyDomain, error) {
	if writeDto.OwnerID == 0 {
		return TradingStrategyDomain{}, fmt.Errorf(
			"%w: 交易策略必須屬於一位使用者", ErrTradingStrategyValidation)
	}

	name := strings.TrimSpace(writeDto.Name)
	if name == "" {
		return TradingStrategyDomain{}, fmt.Errorf(
			"%w: 必須給交易策略取一個名稱", ErrTradingStrategyValidation)
	}

	if strings.ContainsRune(name, '\x00') {
		return TradingStrategyDomain{}, fmt.Errorf(
			"%w: 交易策略名稱不得包含空字元（NUL）", ErrTradingStrategyValidation)
	}

	if len([]rune(name)) > tradingStrategyNameMaxLength {
		return TradingStrategyDomain{}, fmt.Errorf(
			"%w: 交易策略名稱長度上限為 %d 個字",
			ErrTradingStrategyValidation, tradingStrategyNameMaxLength)
	}

	marketDataKind, kindError := market.NewMarketDataKindDomain(writeDto.MarketDataKind)
	if kindError != nil {
		return TradingStrategyDomain{}, fmt.Errorf("%w: %w", ErrTradingStrategyValidation, kindError)
	}

	// A trading strategy only answers buy, sell or hold; what those mean is the bot's or the replay's to say, so a declared trading mode is refused rather than quietly dropped.
	if strings.TrimSpace(writeDto.DeclaredTradingMode) != "" {
		return TradingStrategyDomain{}, fmt.Errorf(
			"%w: 交易策略不再記交易模式——交易方向改由機器人在自己身上選，回測時由那一次說",
			ErrTradingStrategyValidation)
	}

	signalSources, sourcesError := NewTradingStrategySignalSourcesDomain(writeDto.SignalSources)
	if sourcesError != nil {
		return TradingStrategyDomain{}, sourcesError
	}

	if kindMismatch := signalSources.RequireMarketDataKind(marketDataKind); kindMismatch != nil {
		return TradingStrategyDomain{}, kindMismatch
	}

	buyCondition, buyError := NewTradingStrategyConditionDomain(
		writeDto.BuyCondition, signalSources.Labels())
	if buyError != nil {
		return TradingStrategyDomain{}, fmt.Errorf("%w（買入條件）", buyError)
	}

	sellCondition, sellError := NewTradingStrategyConditionDomain(
		writeDto.SellCondition, signalSources.Labels())
	if sellError != nil {
		return TradingStrategyDomain{}, fmt.Errorf("%w（賣出條件）", sellError)
	}

	return TradingStrategyDomain{
		id:             writeDto.ID,
		ownerID:        writeDto.OwnerID,
		name:           name,
		marketDataKind: marketDataKind,
		signalSources:  signalSources,
		buyCondition:   buyCondition,
		sellCondition:  sellCondition,
	}, nil
}

func (tradingStrategyDomain TradingStrategyDomain) ToEntity() TradingStrategy {
	return TradingStrategy{
		ID:             tradingStrategyDomain.id,
		OwnerID:        tradingStrategyDomain.ownerID,
		Name:           tradingStrategyDomain.name,
		MarketDataKind: string(tradingStrategyDomain.marketDataKind.Value()),
		SignalSources:  tradingStrategyDomain.signalSources.ToEntities(),
		ConditionNodes: []TradingStrategyConditionNode{
			tradingStrategyDomain.buyCondition.ToEntity(TradingStrategyConditionSideBuy, 0),
			tradingStrategyDomain.sellCondition.ToEntity(TradingStrategyConditionSideSell, 0),
		},
	}
}

// TradingStrategyNamesDomain names the strategy a trade followed, or says it was deleted; unreadable names mark nothing as deleted.
type TradingStrategyNamesDomain struct {
	namesByID map[uint]string
	readable  bool
}

func NewTradingStrategyNamesDomain(tradingStrategies []TradingStrategy, readable bool) TradingStrategyNamesDomain {
	namesByID := map[uint]string{}
	for _, tradingStrategy := range tradingStrategies {
		namesByID[tradingStrategy.ID] = tradingStrategy.Name
	}

	return TradingStrategyNamesDomain{namesByID: namesByID, readable: readable}
}

// Describe is empty and not deleted for a trade that followed no strategy.
func (namesDomain TradingStrategyNamesDomain) Describe(tradingStrategyID *uint) (string, bool) {
	if tradingStrategyID == nil {
		return "", false
	}

	name, isKnown := namesDomain.namesByID[*tradingStrategyID]

	return name, namesDomain.readable && !isKnown
}

// TradingStrategyMarketDataKindDomain is the kind of market data a stored trading strategy's signal sources all read, refusing in the trading strategy's own words.
type TradingStrategyMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewTradingStrategyMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) TradingStrategyMarketDataKindDomain {
	return TradingStrategyMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain TradingStrategyMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這份交易策略", "一份")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrTradingStrategyValidation, refusal)
	}

	return retained, nil
}
