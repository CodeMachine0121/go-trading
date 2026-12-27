package autoorder

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	// ContractAutoOrderDeadline is how long after its round an order not yet sent is still worth sending; a late order is the very delay auto orders exist to remove.
	ContractAutoOrderDeadline = 2 * time.Minute
	// contractAutoOrderRetryWait is how long an order waits after the venue could not be reached or did not say how a request went.
	contractAutoOrderRetryWait = 5 * time.Second
	// contractAutoOrderProtectionWindow is how long after the open fill a protective order that could not get through is still tried, before the owner is told to place it himself.
	contractAutoOrderProtectionWindow = 5 * time.Minute
	// contractAutoOrderEntryCheckWait is how long a working entry order is left before the venue is asked about it again.
	contractAutoOrderEntryCheckWait = 5 * time.Second
	// contractAutoOrderNoReferenceReason is said when an entry limit cannot be worked out because the round had no reference price.
	contractAutoOrderNoReferenceReason = "這一輪沒有參考價，無法掛限價進場單，不下單"
	contractAutoOrderUnfilledReason    = "進場單沒有成交，已撤單"
	// contractAutoOrderClientIDPrefix marks the venue orders this system placed, so they can be found again by the same id.
	contractAutoOrderClientIDPrefix = "gt-ao-"
)

// ContractAutoOrderStepVo is what an auto order does next.
type ContractAutoOrderStepVo string

const (
	ContractAutoOrderStepClose ContractAutoOrderStepVo = "close"
	ContractAutoOrderStepOpen  ContractAutoOrderStepVo = "open"
	// ContractAutoOrderStepFollowEntry waits on an entry order already at the venue until it fills or is withdrawn.
	ContractAutoOrderStepFollowEntry ContractAutoOrderStepVo = "followEntry"
	ContractAutoOrderStepProtect     ContractAutoOrderStepVo = "protect"
	ContractAutoOrderStepSettle      ContractAutoOrderStepVo = "settle"
)

// ContractAutoOrderDomain carries one auto order through its steps: close what the bot opened, open the new side, guard it, and settle.
// Every decision is made here from what the order has already done and what the bot holds; the caller only performs the calls it is told to.
type ContractAutoOrderDomain struct {
	order ContractAutoOrder
}

func NewContractAutoOrderDomain(order ContractAutoOrder) ContractAutoOrderDomain {
	return ContractAutoOrderDomain{order: order}
}

// NewQueuedContractAutoOrderDomain queues a round's intent for the bot's symbol, due at once and worth sending until the deadline after the round ran.
// The entry tolerance and the entry's fill window come from the bot as it was when the round was booked in.
func NewQueuedContractAutoOrderDomain(
	bot AutoOrderBotVo, roundDueAt time.Time, runNumber int,
	intent ContractAutoOrderIntentDto, ranAt time.Time,
) ContractAutoOrderDomain {
	entryFillDeadline := ranAt.UTC().Add(time.Duration(bot.TriggerIntervalMinutes) * time.Minute)
	order := ContractAutoOrder{
		StrategyBotID:                    bot.ID,
		RoundDueAt:                       roundDueAt.UTC(),
		RunNumber:                        runNumber,
		OwnerUserID:                      bot.OwnerID,
		Symbol:                           bot.Symbol,
		EntrySlippageTolerancePercentage: bot.EntrySlippageTolerancePercentage,
		EntryFillDeadline:                &entryFillDeadline,
		TargetPosition:                   intent.TargetPosition,
		NoOpenReason:                     intent.NoOpenReason,
		Leverage:                         intent.Leverage,
		StopLossPercentage:               intent.StopLossPercentage,
		TakeProfitPercentage:             intent.TakeProfitPercentage,
		Status:                           string(ContractAutoOrderReady),
		NextAttemptAt:                    ranAt.UTC(),
		ExpiresAt:                        ranAt.UTC().Add(ContractAutoOrderDeadline),
		CreatedAt:                        ranAt.UTC(),
	}
	if intent.HasOpenQuantity {
		order.OpenQuantity = decimal.NewNullDecimal(intent.OpenQuantity)
	}
	if intent.ReferencePrice.IsPositive() {
		order.ReferencePrice = decimal.NewNullDecimal(intent.ReferencePrice)
	}

	return ContractAutoOrderDomain{order: order}
}

func (orderDomain ContractAutoOrderDomain) ToEntity() ContractAutoOrder {
	return orderDomain.order
}

func (orderDomain ContractAutoOrderDomain) ID() uint {
	return orderDomain.order.ID
}

func (orderDomain ContractAutoOrderDomain) StrategyBotID() uint {
	return orderDomain.order.StrategyBotID
}

func (orderDomain ContractAutoOrderDomain) OwnerUserID() uint {
	return orderDomain.order.OwnerUserID
}

func (orderDomain ContractAutoOrderDomain) Symbol() string {
	return orderDomain.order.Symbol
}

// IsDispatchableAt is a ready order whose wait is over, or one whose holder's claim ran out, which is how an order cut short by a dying replica is resumed.
func (orderDomain ContractAutoOrderDomain) IsDispatchableAt(now time.Time) bool {
	switch ContractAutoOrderStatusVo(orderDomain.order.Status) {
	case ContractAutoOrderReady:
		return !orderDomain.order.NextAttemptAt.After(now)
	case ContractAutoOrderExecuting:
		claimedUntil := orderDomain.order.ClaimedUntil

		return claimedUntil == nil || !claimedUntil.After(now)
	}

	return false
}

// ClaimedBy is the order as the claim just left it.
func (orderDomain ContractAutoOrderDomain) ClaimedBy(claimant string, claimedUntil time.Time) ContractAutoOrderDomain {
	claimedUntilUtc := claimedUntil.UTC()
	orderDomain.order.Status = string(ContractAutoOrderExecuting)
	orderDomain.order.ClaimedBy = claimant
	orderDomain.order.ClaimedUntil = &claimedUntilUtc

	return orderDomain
}

// NextStep reads what the bot holds now; a step already done is never asked for again, so an order resumed by another replica picks up where it stopped.
func (orderDomain ContractAutoOrderDomain) NextStep(botPosition AutoOrderPositionVo) ContractAutoOrderStepVo {
	order := orderDomain.order
	target := position.TargetPositionVo(order.TargetPosition)
	holdsSomething := !orderDomain.isFlat(botPosition)

	if !order.CloseDone && !order.OpenDone {
		if holdsSomething && botPosition.Direction == target {
			return ContractAutoOrderStepSettle
		}
		if !holdsSomething && target == position.TargetPositionFlat {
			return ContractAutoOrderStepSettle
		}
	}

	if !order.CloseDone && holdsSomething && botPosition.Direction != target {
		return ContractAutoOrderStepClose
	}

	if target != position.TargetPositionFlat && !order.OpenDone {
		if order.EntryPlacedAt != nil {
			return ContractAutoOrderStepFollowEntry
		}
		if _, refused := orderDomain.openRefusal(); refused {
			return ContractAutoOrderStepSettle
		}

		return ContractAutoOrderStepOpen
	}

	wantsProtection := order.StopLossPrice.Valid || order.TakeProfitPrice.Valid
	if order.OpenDone && wantsProtection && !order.ProtectionDone {
		return ContractAutoOrderStepProtect
	}

	return ContractAutoOrderStepSettle
}

// RefusalToSend names why no new market order may go out now; it is asked only before sending something the venue has no record of, so an order already sent is always followed up.
func (orderDomain ContractAutoOrderDomain) RefusalToSend(
	now time.Time, botRunning bool, autoOrderEnabled bool, hasContractTradingKey bool,
) (ContractAutoOrderDomain, bool) {
	reason := ""

	switch {
	case !autoOrderEnabled:
		reason = "自動下單已關閉，沒有下單"
	case !botRunning:
		reason = "機器人已停止，沒有下單"
	case !hasContractTradingKey:
		reason = "沒有可交易合約的幣安交易金鑰，沒有下單"
	case !now.Before(orderDomain.order.ExpiresAt):
		reason = "訊號已經過時，沒有下單"
	default:
		return orderDomain, false
	}

	// A reverse whose close already went through did something real; saying it gave up would hide that the bot is now flat.
	if orderDomain.order.CloseDone && !orderDomain.order.ClosePositionVanished {
		return orderDomain.withOpenFailure(reason, now), true
	}

	return orderDomain.settledAs(ContractAutoOrderAbandoned, reason, now), true
}

// CloseOrderFor closes no more than the bot opened and no more than the venue still holds on that side; false means nothing is left to close.
func (orderDomain ContractAutoOrderDomain) CloseOrderFor(
	botPosition AutoOrderPositionVo, exchangePosition ContractExchangePositionVo,
) (ContractMarketOrderVo, bool) {
	held := exchangePosition.LongQuantity
	side := ContractOrderSideSell
	if botPosition.Direction == position.TargetPositionShort {
		held = exchangePosition.ShortQuantity
		side = ContractOrderSideBuy
	}

	quantity := decimal.Min(botPosition.Quantity, held)
	if !quantity.IsPositive() {
		return ContractMarketOrderVo{}, false
	}

	return ContractMarketOrderVo{
		Symbol: orderDomain.order.Symbol, Side: side, Quantity: quantity, ReduceOnly: true,
		ClientOrderID: orderDomain.CloseClientOrderID(),
	}, true
}

// ProtectiveClientIDsOf are the orders guarding the bot's position, which are taken down before it is closed.
func (orderDomain ContractAutoOrderDomain) ProtectiveClientIDsOf(botPosition AutoOrderPositionVo) []string {
	clientIDs := []string{}
	for _, clientID := range []string{botPosition.StopLossClientID, botPosition.TakeProfitClientID} {
		if clientID != "" {
			clientIDs = append(clientIDs, clientID)
		}
	}

	return clientIDs
}

func (orderDomain ContractAutoOrderDomain) CloseClientOrderID() string {
	return orderDomain.clientOrderID("close")
}

func (orderDomain ContractAutoOrderDomain) OpenClientOrderID() string {
	return orderDomain.clientOrderID("open")
}

// AfterClose leaves the bot flat whatever was filled, since it closed everything of its own the venue still held.
func (orderDomain ContractAutoOrderDomain) AfterClose(
	botPosition AutoOrderPositionVo, fill ContractOrderFillVo,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	orderDomain.order.CloseDone = true
	orderDomain.order.ClosedDirection = string(botPosition.Direction)
	orderDomain.order.ClosedQuantity = decimal.NewNullDecimal(fill.ExecutedQuantity)
	orderDomain.order.CloseAveragePrice = decimal.NewNullDecimal(fill.AveragePrice)

	return orderDomain, AutoOrderPositionVo{}
}

// AfterCloseVanished is a close that found nothing left at the venue, most likely because a protective order already fired.
func (orderDomain ContractAutoOrderDomain) AfterCloseVanished(
	botPosition AutoOrderPositionVo,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	orderDomain.order.CloseDone = true
	orderDomain.order.ClosedDirection = string(botPosition.Direction)
	orderDomain.order.ClosePositionVanished = true

	return orderDomain, AutoOrderPositionVo{}
}

// EntryOrder is the limit order that opens the target side, priced the tolerance away from the reference and rounded to the tick toward the reference, so the tolerance is never exceeded.
// False means the contract has no tick size to round to.
func (orderDomain ContractAutoOrderDomain) EntryOrder(tickSize decimal.Decimal) (ContractLimitOrderVo, bool) {
	if !tickSize.IsPositive() {
		return ContractLimitOrderVo{}, false
	}

	order := orderDomain.order
	tolerance := order.EntrySlippageTolerancePercentage.Div(decimal.NewFromInt(100))
	side := ContractOrderSideBuy
	price := order.ReferencePrice.Decimal.Mul(decimal.NewFromInt(1).Add(tolerance)).Div(tickSize).Floor().Mul(tickSize)
	if position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort {
		side = ContractOrderSideSell
		price = order.ReferencePrice.Decimal.Mul(decimal.NewFromInt(1).Sub(tolerance)).Div(tickSize).Ceil().Mul(tickSize)
	}

	return ContractLimitOrderVo{
		Symbol: order.Symbol, Side: side, Quantity: order.OpenQuantity.Decimal, Price: price,
		ClientOrderID: orderDomain.OpenClientOrderID(),
	}, true
}

// SettledWithoutTickSize ends an order whose entry limit cannot be rounded to a price the venue accepts.
func (orderDomain ContractAutoOrderDomain) SettledWithoutTickSize(now time.Time) ContractAutoOrderDomain {
	return orderDomain.withOpenFailure("這個合約標的還沒有價格跳動單位，無法掛限價進場單，不下單", now)
}

// AfterEntryPlaced records the entry order the venue now holds; the bot holds nothing more until it fills.
func (orderDomain ContractAutoOrderDomain) AfterEntryPlaced(
	entryOrder ContractLimitOrderVo, state ContractOrderStateVo, now time.Time,
) ContractAutoOrderDomain {
	placedAt := now.UTC()
	orderDomain.order.EntryPlacedAt = &placedAt
	orderDomain.order.EntryLimitPrice = decimal.NewNullDecimal(entryOrder.Price)
	orderDomain.order.EntryExchangeOrderID = state.ExchangeOrderID
	orderDomain.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)
	orderDomain.order.EntryStatus = string(ContractEntryWorking)

	return orderDomain
}

// ShouldWithdrawEntryAt is whether a working entry order must come down: its fill window is over, a newer conclusion is waiting, or the owner pulled a brake.
// An entry that has not filled is an order not yet carried out, and pulling a brake means none should be.
func (orderDomain ContractAutoOrderDomain) ShouldWithdrawEntryAt(
	now time.Time, laterOrderQueued bool, botRunning bool, autoOrderEnabled bool,
) bool {
	deadline := orderDomain.order.EntryFillDeadline

	return laterOrderQueued || !botRunning || !autoOrderEnabled || deadline == nil || !now.Before(*deadline)
}

// AwaitingEntry hands a working entry order back to wait, keeping what it has filled so far for the round's history.
func (orderDomain ContractAutoOrderDomain) AwaitingEntry(state ContractOrderStateVo, now time.Time) ContractAutoOrderDomain {
	orderDomain.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)

	return orderDomain.waitingUntil(now.Add(contractAutoOrderEntryCheckWait))
}

// ResolveEntry closes the book on an entry order that will execute no more: what it filled is the bot's position, guarded as any open is.
// An entry that filled nothing settles the order as unfilled, and true says so.
func (orderDomain ContractAutoOrderDomain) ResolveEntry(
	botPosition AutoOrderPositionVo, state ContractOrderStateVo, tickSize decimal.Decimal, now time.Time,
) (ContractAutoOrderDomain, AutoOrderPositionVo, bool) {
	orderDomain.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)

	if !state.ExecutedQuantity.IsPositive() {
		orderDomain.order.EntryStatus = string(ContractEntryUnfilled)
		if orderDomain.order.CloseDone && !orderDomain.order.ClosePositionVanished {
			return orderDomain.withOpenFailure(contractAutoOrderUnfilledReason, now), botPosition, true
		}

		return orderDomain.settledAs(ContractAutoOrderUnfilled, contractAutoOrderUnfilledReason, now), botPosition, true
	}

	orderDomain.order.EntryStatus = string(ContractEntryFilled)
	if state.ExecutedQuantity.LessThan(orderDomain.order.OpenQuantity.Decimal) {
		orderDomain.order.EntryStatus = string(ContractEntryPartiallyFilled)
	}

	filled, filledPosition := orderDomain.AfterOpen(botPosition, ContractOrderFillVo{
		ExecutedQuantity: state.ExecutedQuantity, AveragePrice: state.AveragePrice,
	}, tickSize, now)

	return filled, filledPosition, false
}

// EntrySlippagePercentage is how far the entry fill sits from the reference price, positive when it cost the owner; false until the entry filled something.
func (orderDomain ContractAutoOrderDomain) EntrySlippagePercentage() (decimal.Decimal, bool) {
	order := orderDomain.order
	if !order.OpenDone || !order.OpenAveragePrice.Valid || !order.ReferencePrice.Valid ||
		!order.ReferencePrice.Decimal.IsPositive() {
		return decimal.Zero, false
	}

	costlier := order.OpenAveragePrice.Decimal.Sub(order.ReferencePrice.Decimal)
	if position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort {
		costlier = costlier.Neg()
	}

	return costlier.Div(order.ReferencePrice.Decimal).Mul(decimal.NewFromInt(100)).Round(3), true
}

// OpenLeverage is whole, since the open step is never reached with a fractional one (see NextStep).
func (orderDomain ContractAutoOrderDomain) OpenLeverage() int {
	return int(orderDomain.order.Leverage.IntPart())
}

// AfterOpen works the stop and target out from the actual fill, so the distances the owner set are measured from where he really got in.
func (orderDomain ContractAutoOrderDomain) AfterOpen(
	botPosition AutoOrderPositionVo, fill ContractOrderFillVo, tickSize decimal.Decimal, now time.Time,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	order := orderDomain.order
	isShort := position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort
	hundred := decimal.NewFromInt(100)
	openedAt := now.UTC()

	order.OpenDone = true
	order.OpenedQuantity = decimal.NewNullDecimal(fill.ExecutedQuantity)
	order.OpenAveragePrice = decimal.NewNullDecimal(fill.AveragePrice)
	order.OpenedAt = &openedAt

	// Each exit lies on its own side of the fill; a short swaps them. Rounded to the nearest quotable price.
	exits := []struct {
		percentage decimal.Decimal
		below      bool
		price      *decimal.NullDecimal
	}{
		{order.StopLossPercentage, !isShort, &order.StopLossPrice},
		{order.TakeProfitPercentage, isShort, &order.TakeProfitPrice},
	}
	for _, exit := range exits {
		if !exit.percentage.IsPositive() {
			continue
		}

		distance := fill.AveragePrice.Mul(exit.percentage).Div(hundred)
		exitPrice := fill.AveragePrice.Add(distance)
		if exit.below {
			exitPrice = fill.AveragePrice.Sub(distance)
		}
		if tickSize.IsPositive() {
			exitPrice = exitPrice.Div(tickSize).Round(0).Mul(tickSize)
		}
		*exit.price = decimal.NewNullDecimal(exitPrice)
	}

	orderDomain.order = order

	return orderDomain, AutoOrderPositionVo{
		Direction: position.TargetPositionVo(order.TargetPosition), Quantity: fill.ExecutedQuantity,
		StopLossClientID: botPosition.StopLossClientID, TakeProfitClientID: botPosition.TakeProfitClientID,
	}
}

// ProtectiveOrders lists the stop and target to place, each only when its distance was set; they close the opened quantity and never open the other way.
func (orderDomain ContractAutoOrderDomain) ProtectiveOrders() []ContractProtectiveOrderVo {
	order := orderDomain.order
	side := ContractOrderSideSell
	if position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort {
		side = ContractOrderSideBuy
	}

	protectiveOrders := []ContractProtectiveOrderVo{}
	if order.StopLossPrice.Valid {
		protectiveOrders = append(protectiveOrders, ContractProtectiveOrderVo{
			Symbol: order.Symbol, Side: side, Kind: ContractProtectiveOrderStopLoss,
			TriggerPrice: order.StopLossPrice.Decimal, Quantity: order.OpenedQuantity.Decimal,
			ClientOrderID: orderDomain.clientOrderID("sl"),
		})
	}
	if order.TakeProfitPrice.Valid {
		protectiveOrders = append(protectiveOrders, ContractProtectiveOrderVo{
			Symbol: order.Symbol, Side: side, Kind: ContractProtectiveOrderTakeProfit,
			TriggerPrice: order.TakeProfitPrice.Decimal, Quantity: order.OpenedQuantity.Decimal,
			ClientOrderID: orderDomain.clientOrderID("tp"),
		})
	}

	return protectiveOrders
}

// MayKeepTryingProtectionAt is whether a protective order that could not get through is still worth another attempt rather than handing it to the owner.
func (orderDomain ContractAutoOrderDomain) MayKeepTryingProtectionAt(now time.Time) bool {
	openedAt := orderDomain.order.OpenedAt
	if openedAt == nil {
		return false
	}

	return now.Before(openedAt.Add(contractAutoOrderProtectionWindow))
}

// AfterProtection records which protective orders are in place and hands their ids to the bot's position, so its next close takes them down.
// An unconfirmed one counts as missing, since the owner cannot rely on it, but its id is kept too: if the venue did take it, the next close must still take it down.
func (orderDomain ContractAutoOrderDomain) AfterProtection(
	botPosition AutoOrderPositionVo, placed map[ContractProtectiveOrderKindVo]bool,
	unconfirmed map[ContractProtectiveOrderKindVo]bool,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	order := orderDomain.order
	order.StopLossPlaced = order.StopLossPrice.Valid && placed[ContractProtectiveOrderStopLoss]
	order.TakeProfitPlaced = order.TakeProfitPrice.Valid && placed[ContractProtectiveOrderTakeProfit]
	order.ProtectionMissing = (order.StopLossPrice.Valid && !order.StopLossPlaced) ||
		(order.TakeProfitPrice.Valid && !order.TakeProfitPlaced)
	order.ProtectionDone = true

	botPosition.StopLossClientID = ""
	if order.StopLossPlaced || (order.StopLossPrice.Valid && unconfirmed[ContractProtectiveOrderStopLoss]) {
		botPosition.StopLossClientID = orderDomain.clientOrderID("sl")
	}
	botPosition.TakeProfitClientID = ""
	if order.TakeProfitPlaced || (order.TakeProfitPrice.Valid && unconfirmed[ContractProtectiveOrderTakeProfit]) {
		botPosition.TakeProfitClientID = orderDomain.clientOrderID("tp")
	}

	orderDomain.order = order

	return orderDomain, botPosition
}

// Rescheduled hands the order back to wait, so whichever replica takes it next asks the venue before sending anything again.
func (orderDomain ContractAutoOrderDomain) Rescheduled(now time.Time) ContractAutoOrderDomain {
	orderDomain.order.AttemptCount++

	return orderDomain.waitingUntil(now.Add(contractAutoOrderRetryWait))
}

// waitingUntil releases the claim and leaves the order ready for whichever replica looks next after nextAttemptAt.
func (orderDomain ContractAutoOrderDomain) waitingUntil(nextAttemptAt time.Time) ContractAutoOrderDomain {
	orderDomain.order.Status = string(ContractAutoOrderReady)
	orderDomain.order.NextAttemptAt = nextAttemptAt.UTC()
	orderDomain.order.ClaimedBy = ""
	orderDomain.order.ClaimedUntil = nil

	return orderDomain
}

// Settled ends an order that reached NextStep's settle: everything it set out to do is done, or there was nothing it could do.
func (orderDomain ContractAutoOrderDomain) Settled(botPosition AutoOrderPositionVo, now time.Time) ContractAutoOrderDomain {
	order := orderDomain.order
	target := position.TargetPositionVo(order.TargetPosition)

	if !order.CloseDone && !order.OpenDone {
		if !orderDomain.isFlat(botPosition) && botPosition.Direction == target {
			return orderDomain.settledAs(ContractAutoOrderNotPlaced,
				fmt.Sprintf("已經持有%s倉，不加倉", orderDomain.directionInWords(target)), now)
		}
		if orderDomain.isFlat(botPosition) && target == position.TargetPositionFlat {
			return orderDomain.settledAs(ContractAutoOrderNotPlaced, "沒有自動開出的倉位，不需要平倉", now)
		}
	}

	if target != position.TargetPositionFlat && !order.OpenDone {
		if reason, refused := orderDomain.openRefusal(); refused {
			return orderDomain.withOpenFailure(reason, now)
		}
	}

	vanishedNote := ""
	if order.ClosePositionVanished {
		vanishedNote = "幣安上已沒有這筆倉位（可能已觸發止損或止盈）"
	}
	if !order.OpenDone && order.ClosePositionVanished {
		return orderDomain.settledAs(ContractAutoOrderNotPlaced, vanishedNote, now)
	}

	return orderDomain.settledAs(ContractAutoOrderFilled, vanishedNote, now)
}

// SettledByFailure ends the order on the venue's refusal and says which of the owner's bots must have auto order switched off: all of them, only contract bots, or none.
func (orderDomain ContractAutoOrderDomain) SettledByFailure(
	call ContractOrderCallVo, now time.Time,
) (ContractAutoOrderDomain, AutoOrderSwitchOffVo) {
	switch call.Failure {
	case ContractOrderFailureKeyRejected:
		return orderDomain.withOpenFailure(
				"幣安不接受你的交易金鑰，已關掉你所有機器人的自動下單，請重存金鑰", now),
			AutoOrderSwitchOffVo{IsNeeded: true, MarketDataKinds: []string{}}
	case ContractOrderFailureNoContractPermission:
		return orderDomain.withOpenFailure(
				"你的幣安交易金鑰沒有合約交易權限，已關掉你所有合約機器人的自動下單，請到幣安開權限後重存金鑰", now),
			AutoOrderSwitchOffVo{IsNeeded: true, MarketDataKinds: []string{string(market.MarketDataKindContractKCandle)}}
	case ContractOrderFailureInsufficientBalance:
		return orderDomain.withOpenFailure("餘額不足", now), AutoOrderSwitchOffVo{}
	case ContractOrderFailureVenueRefused:
		return orderDomain.withOpenFailure("交易所不收這一筆："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
	case ContractOrderFailureAccountSettingRefused:
		return orderDomain.withOpenFailure("幣安帳戶設定不符："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
	}

	return orderDomain.withOpenFailure("幣安拒絕："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
}

// SettledInHedgeMode ends an order on an account holding long and short separately, which the bot's single-position acts do not fit.
func (orderDomain ContractAutoOrderDomain) SettledInHedgeMode(now time.Time) ContractAutoOrderDomain {
	return orderDomain.withOpenFailure("請先在幣安把持倉模式改成單向持倉", now)
}

// SettledWithoutKey ends an order whose owner no longer has a key that may trade contracts, so nothing at the venue can be asked or cancelled any more.
func (orderDomain ContractAutoOrderDomain) SettledWithoutKey(now time.Time) ContractAutoOrderDomain {
	return orderDomain.withOpenFailure("沒有可交易合約的幣安交易金鑰", now)
}

// SettledUnsealable ends an order whose trading key this system cannot open, which no retry would fix.
func (orderDomain ContractAutoOrderDomain) SettledUnsealable(now time.Time) ContractAutoOrderDomain {
	return orderDomain.withOpenFailure("系統目前無法開啟你的幣安交易金鑰", now)
}

// ToResultDto names the act from what was done, so a reverse reads as one act rather than two.
func (orderDomain ContractAutoOrderDomain) ToResultDto() ContractAutoOrderResultDto {
	resultDto := orderDomain.order.ToResultDto(orderDomain.ActionInWords())
	if slippage, hasSlippage := orderDomain.EntrySlippagePercentage(); hasSlippage {
		resultDto.EntrySlippagePercentage = &slippage
	}

	return resultDto
}

// ActionInWords is the act the order carried out, or the one it meant to when it did nothing.
func (orderDomain ContractAutoOrderDomain) ActionInWords() string {
	order := orderDomain.order
	target := position.TargetPositionVo(order.TargetPosition)
	closedSomething := order.CloseDone && !order.ClosePositionVanished

	switch {
	case closedSomething && order.OpenDone:
		return "反手做" + orderDomain.directionInWords(target)
	case order.OpenDone:
		return "做" + orderDomain.directionInWords(target)
	case closedSomething:
		return "平" + orderDomain.directionInWords(position.TargetPositionVo(order.ClosedDirection))
	case target == position.TargetPositionFlat:
		return "平倉"
	}

	return "做" + orderDomain.directionInWords(target)
}

// MissingProtectionInWords names the protective orders that should be in place and are not; empty when nothing is missing.
func (orderDomain ContractAutoOrderDomain) MissingProtectionInWords() string {
	order := orderDomain.order
	missing := []string{}
	if order.StopLossPrice.Valid && !order.StopLossPlaced {
		missing = append(missing, "止損")
	}
	if order.TakeProfitPrice.Valid && !order.TakeProfitPlaced {
		missing = append(missing, "止盈")
	}

	return strings.Join(missing, "與")
}

func (orderDomain ContractAutoOrderDomain) Outcome() ContractAutoOrderOutcomeVo {
	return ContractAutoOrderOutcomeVo(orderDomain.order.Outcome)
}

// withOpenFailure keeps a reverse honest: when the close already went through, the order is partly done and says so.
// An entry order still working when the order ends this way may rest at the venue with nobody to cancel it, so the owner is told to.
func (orderDomain ContractAutoOrderDomain) withOpenFailure(reason string, now time.Time) ContractAutoOrderDomain {
	order := orderDomain.order
	if order.EntryStatus == string(ContractEntryWorking) {
		reason += "；進場單可能還掛在幣安上，請自己到幣安撤單"
	}
	if order.CloseDone && !order.ClosePositionVanished && !order.OpenDone {
		return orderDomain.settledAs(ContractAutoOrderPartiallyDone,
			fmt.Sprintf("已平倉，但做%s沒開成：%s",
				orderDomain.directionInWords(position.TargetPositionVo(order.TargetPosition)), reason), now)
	}

	return orderDomain.settledAs(ContractAutoOrderNotPlaced, reason, now)
}

func (orderDomain ContractAutoOrderDomain) settledAs(
	outcome ContractAutoOrderOutcomeVo, reason string, now time.Time,
) ContractAutoOrderDomain {
	settledAt := now.UTC()
	orderDomain.order.Status = string(ContractAutoOrderSettled)
	orderDomain.order.Outcome = string(outcome)
	orderDomain.order.Reason = reason
	orderDomain.order.ClaimedBy = ""
	orderDomain.order.ClaimedUntil = nil
	orderDomain.order.SettledAt = &settledAt

	return orderDomain
}

// openRefusal is why the target side cannot be opened at all: nothing the venue would accept, or a leverage the venue cannot be set to.
func (orderDomain ContractAutoOrderDomain) openRefusal() (string, bool) {
	order := orderDomain.order
	if !order.OpenQuantity.Valid {
		return order.NoOpenReason, true
	}
	if !order.ReferencePrice.Valid {
		return contractAutoOrderNoReferenceReason, true
	}
	if !order.Leverage.Equal(order.Leverage.Truncate(0)) {
		return "交易所不收這一筆：幣安只接受整數槓桿", true
	}

	return "", false
}

func (orderDomain ContractAutoOrderDomain) isFlat(botPosition AutoOrderPositionVo) bool {
	return (botPosition.Direction != position.TargetPositionLong && botPosition.Direction != position.TargetPositionShort) ||
		!botPosition.Quantity.IsPositive()
}

func (orderDomain ContractAutoOrderDomain) clientOrderID(step string) string {
	return fmt.Sprintf("%s%d-%s", contractAutoOrderClientIDPrefix, orderDomain.order.ID, step)
}

func (orderDomain ContractAutoOrderDomain) directionInWords(direction position.TargetPositionVo) string {
	if direction == position.TargetPositionShort {
		return "空"
	}

	return "多"
}

// autoOrderContractSymbolSuffix keeps a contract message from being mistaken for the same-named spot market.
const autoOrderContractSymbolSuffix = " 永續合約"

// ContractAutoOrderMessageDomain writes what an auto order did for its owner's Telegram; a missing stop leads the message, since it is the one thing he must act on at once.
type ContractAutoOrderMessageDomain struct {
	botName string
	symbol  string
	order   ContractAutoOrderDomain
}

func NewContractAutoOrderMessageDomain(
	botName string, symbol string, order ContractAutoOrderDomain,
) ContractAutoOrderMessageDomain {
	return ContractAutoOrderMessageDomain{botName: botName, symbol: symbol, order: order}
}

func (messageDomain ContractAutoOrderMessageDomain) Text() string {
	result := messageDomain.order.ToResultDto()
	lines := []string{}

	if missing := messageDomain.order.MissingProtectionInWords(); missing != "" {
		lines = append(lines, fmt.Sprintf("⚠️ %s沒有掛上，請立刻到幣安自己處理", missing))
	}

	lines = append(lines,
		fmt.Sprintf("🤖【自動下單】%s", messageDomain.botName),
		fmt.Sprintf("%s%s｜%s", messageDomain.symbol, autoOrderContractSymbolSuffix, result.Action))

	if result.ClosedQuantity != nil && result.CloseAveragePrice != nil {
		lines = append(lines, fmt.Sprintf("✅ 平倉 %s @ %s",
			result.ClosedQuantity.String(), result.CloseAveragePrice.String()))
	}
	if result.OpenedQuantity != nil && result.OpenAveragePrice != nil {
		lines = append(lines, fmt.Sprintf("✅ 成交 %s @ %s",
			result.OpenedQuantity.String(), result.OpenAveragePrice.String()))
	}

	if result.ReferencePrice != nil && result.EntryLimitPrice != nil {
		entryFigures := []string{"參考價 " + result.ReferencePrice.String(), "限價 " + result.EntryLimitPrice.String()}
		if result.EntrySlippagePercentage != nil {
			sign := ""
			if result.EntrySlippagePercentage.IsPositive() {
				sign = "+"
			}
			entryFigures = append(entryFigures, fmt.Sprintf("滑價 %s%s%%", sign, result.EntrySlippagePercentage.StringFixed(3)))
		}
		lines = append(lines, "📌 "+strings.Join(entryFigures, "｜"))
	}

	exits := []string{}
	if result.StopLossPrice != nil {
		exits = append(exits, "止損 "+result.StopLossPrice.String())
	}
	if result.TakeProfitPrice != nil {
		exits = append(exits, "止盈 "+result.TakeProfitPrice.String())
	}
	if len(exits) > 0 {
		lines = append(lines, "🛡 "+strings.Join(exits, "｜"))
	}

	if result.EntryStatus == string(ContractEntryPartiallyFilled) &&
		result.OpenedQuantity != nil && result.RequestedQuantity != nil {
		lines = append(lines, fmt.Sprintf("⚠️ 部分成交 %s／%s，其餘已撤單",
			result.OpenedQuantity.String(), result.RequestedQuantity.String()))
	}

	if result.Reason != "" {
		mark := "❌ "
		switch messageDomain.order.Outcome() {
		case ContractAutoOrderFilled:
			mark = "ℹ️ "
		case ContractAutoOrderPartiallyDone:
			mark = "⚠️ "
		}
		lines = append(lines, mark+result.Reason)
	}

	return strings.Join(lines, "\n")
}
