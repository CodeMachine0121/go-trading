package autoorder

import (
	"context"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=autoorder -self_package=github.com/CodeMachine0121/go-trading/internal/autoorder -mock_names=IContractOrderProxy=MockContractOrderProxy,IContractAutoOrderRepository=MockContractAutoOrderRepository,ITransactionRepository=MockTransactionRepository,IAutoOrderBotReader=MockAutoOrderBotReader,IStrategyBotPositionRecorder=MockStrategyBotPositionRecorder,IStrategyBotAutoOrderDisabler=MockStrategyBotAutoOrderDisabler

// IContractOrderProxy trades perpetual contracts on an exchange with a person's own trading key; Binance is currently the only implementation.
// Every answer, including the venue's refusals and failures on this side, comes back as a call outcome rather than an error, and none carries either key string.
type IContractOrderProxy interface {
	// ReadPositionMode reports whether the account holds long and short separately (hedge mode) rather than as one net position.
	ReadPositionMode(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo,
	) (bool, ContractOrderCallVo)

	ReadPosition(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string,
	) (ContractExchangePositionVo, ContractOrderCallVo)

	// PrepareIsolatedLeverage sets the contract to isolated margin and the given leverage; already being so counts as done.
	PrepareIsolatedLeverage(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, leverage int,
	) ContractOrderCallVo

	PlaceMarketOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order ContractMarketOrderVo,
	) (ContractOrderFillVo, ContractOrderCallVo)

	// FindMarketOrder looks an order up by its client order id; a venue with no record of it answers not found.
	FindMarketOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
	) (ContractOrderFillVo, ContractOrderCallVo)

	// PlaceLimitOrder rests a limit order until it fills or is cancelled; the answer is the order as it stood once accepted.
	PlaceLimitOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order ContractLimitOrderVo,
	) (ContractOrderStateVo, ContractOrderCallVo)

	// FindOrder reports where an order stands by its client order id; a venue with no record of it answers not found.
	FindOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
	) (ContractOrderStateVo, ContractOrderCallVo)

	// CancelOrder answers the order as it ended; an order no longer open (filled already, or unknown) answers not found.
	CancelOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
	) (ContractOrderStateVo, ContractOrderCallVo)

	PlaceProtectiveOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order ContractProtectiveOrderVo,
	) ContractOrderCallVo

	// FindProtectiveOrder answers not found for an order the venue has no record of.
	FindProtectiveOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
	) ContractOrderCallVo

	// CancelProtectiveOrder treats an order already gone (triggered, cancelled or never placed) as cancelled.
	CancelProtectiveOrder(
		executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
	) ContractOrderCallVo
}

// IContractAutoOrderRepository holds auto orders waiting to be carried out; every write after Enqueue is guarded by who holds the order, so two replicas can never both carry one out.
type IContractAutoOrderRepository interface {
	// Enqueue takes part in a surrounding transaction; a second order for the same watched symbol's round is silently dropped.
	Enqueue(executionContext context.Context, contractAutoOrder ContractAutoOrder) error

	// FindDispatchCandidates returns, oldest first and at most limit, each bot's oldest unsettled order per watched symbol, so one symbol's orders run one after another while different symbols never wait on each other.
	FindDispatchCandidates(executionContext context.Context, limit int) ([]ContractAutoOrder, error)

	// Claim takes the order for claimant when it is ready and due at moment, or its holder's claim ran out by moment; false means another replica has it.
	Claim(
		executionContext context.Context, id uint, claimant string, moment time.Time, claimedUntil time.Time,
	) (bool, error)

	// SaveProgress writes everything the order has done and become, takes part in a surrounding transaction, and reports false when claimant no longer holds it.
	SaveProgress(
		executionContext context.Context, contractAutoOrder ContractAutoOrder, claimant string,
	) (bool, error)

	// ExistsUnsettledAfter reports whether the bot has an unsettled order on the same symbol queued after the given one, which is a newer conclusion waiting its turn.
	ExistsUnsettledAfter(executionContext context.Context, strategyBotID uint, symbol string, id uint) (bool, error)

	// ExistsUnsettled reports whether the bot has any order on the symbol not yet settled.
	ExistsUnsettled(executionContext context.Context, strategyBotID uint, symbol string) (bool, error)

	// ExistsOutstandingEntry reports whether an unsettled order of the bot has an entry order at the venue that has not been resolved.
	ExistsOutstandingEntry(executionContext context.Context, strategyBotID uint) (bool, error)

	// FindByBotRunNumbers returns the bot's orders queued by the given rounds.
	FindByBotRunNumbers(
		executionContext context.Context, strategyBotID uint, runNumbers []int,
	) ([]ContractAutoOrder, error)
}

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that one.
	Atomically(executionContext context.Context, work func(transactionContext context.Context) error) error
}

// IAutoOrderBotReader reads the bot an auto order belongs to, together with what it holds on the order's symbol.
type IAutoOrderBotReader interface {
	// ReadAutoOrderBot fails for a bot that no longer exists.
	ReadAutoOrderBot(executionContext context.Context, strategyBotID uint, symbol string) (AutoOrderBotVo, error)
}

// IStrategyBotPositionRecorder writes down what auto orders left a strategy bot holding.
type IStrategyBotPositionRecorder interface {
	// UpdateAutoOrderPosition writes only the auto-order position of one watched symbol and takes part in a surrounding transaction.
	UpdateAutoOrderPosition(
		executionContext context.Context, id uint, symbol string, position AutoOrderPositionVo,
	) error
}

// IStrategyBotAutoOrderDisabler takes auto order away from the strategy bots a trading key can no longer back.
type IStrategyBotAutoOrderDisabler interface {
	// DisableAutoOrderByOwner switches auto order off on the owner's bots of the given market data kinds, or on all of them when none is given; it takes part in a surrounding transaction.
	DisableAutoOrderByOwner(executionContext context.Context, ownerID uint, marketDataKinds []string) error
}
