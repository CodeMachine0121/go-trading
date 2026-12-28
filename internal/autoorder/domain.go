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
	// ContractAutoOrderDeadline is how long after its round an order not yet sent is still worth sending; a late order
	// is the very delay auto orders exist to remove.
	ContractAutoOrderDeadline = 2 * time.Minute
	// contractAutoOrderRetryWait is how long an order waits after the venue could not be reached or did not say how a
	// request went.
	contractAutoOrderRetryWait = 5 * time.Second
	// contractAutoOrderProtectionWindow is how long after the open fill a protective order that could not get through
	// is still tried, before the owner is told to place it himself.
	contractAutoOrderProtectionWindow = 5 * time.Minute
	// contractAutoOrderEntryCheckWait is how long a working entry order is left before the venue is asked about it
	// again.
	contractAutoOrderEntryCheckWait = 5 * time.Second
	// contractAutoOrderNoReferenceReason is said when an entry limit cannot be worked out because the round had no
	// reference price.
	contractAutoOrderNoReferenceReason = "這一輪沒有參考價，無法掛限價進場單，不下單"
	contractAutoOrderUnfilledReason    = "進場單沒有成交，已撤單"
	// contractAutoOrderClientIDPrefix marks the venue orders this system placed, so they can be found again by the same
	// id.
	contractAutoOrderClientIDPrefix = "gt-ao-"
)

// ContractAutoOrderDomain carries one auto order through its steps: close what the bot opened, open the new side, guard
// it, and settle. Every decision is made here from what the order has already done and what the bot holds; the caller
// only performs the calls it is told to.
type ContractAutoOrderDomain struct {
	order ContractAutoOrder
}

func NewContractAutoOrderDomain(order ContractAutoOrder) ContractAutoOrderDomain {
	return ContractAutoOrderDomain{order: order}
}

// NewQueuedContractAutoOrderDomain queues a round's intent for the bot's symbol, due at once and worth sending until
// the deadline after the round ran. The entry tolerance and the entry's fill window come from the bot as it was when
// the round was booked in.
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

func (c ContractAutoOrderDomain) ToEntity() ContractAutoOrder {
	return c.order
}

func (c ContractAutoOrderDomain) ID() uint {
	return c.order.ID
}

func (c ContractAutoOrderDomain) StrategyBotID() uint {
	return c.order.StrategyBotID
}

func (c ContractAutoOrderDomain) OwnerUserID() uint {
	return c.order.OwnerUserID
}

func (c ContractAutoOrderDomain) Symbol() string {
	return c.order.Symbol
}

// IsDispatchableAt is a ready order whose wait is over, or one whose holder's claim ran out, which is how an order cut
// short by a dying replica is resumed.
func (c ContractAutoOrderDomain) IsDispatchableAt(now time.Time) bool {
	switch ContractAutoOrderStatusVo(c.order.Status) {
	case ContractAutoOrderReady:
		return !c.order.NextAttemptAt.After(now)
	case ContractAutoOrderExecuting:
		claimedUntil := c.order.ClaimedUntil

		return claimedUntil == nil || !claimedUntil.After(now)
	}

	return false
}

// ClaimedBy is the order as the claim just left it.
func (c ContractAutoOrderDomain) ClaimedBy(claimant string, claimedUntil time.Time) ContractAutoOrderDomain {
	claimedUntilUtc := claimedUntil.UTC()
	c.order.Status = string(ContractAutoOrderExecuting)
	c.order.ClaimedBy = claimant
	c.order.ClaimedUntil = &claimedUntilUtc

	return c
}

// NextStep reads what the bot holds now; a step already done is never asked for again, so an order resumed by another
// replica picks up where it stopped.
func (c ContractAutoOrderDomain) NextStep(botPosition AutoOrderPositionVo) ContractAutoOrderStepVo {
	order := c.order
	target := position.TargetPositionVo(order.TargetPosition)
	holdsSomething := !c.isFlat(botPosition)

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
		if _, refused := c.openRefusal(); refused {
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

// RefusalToSend names why no new market order may go out now; it is asked only before sending something the venue has
// no record of, so an order already sent is always followed up.
func (c ContractAutoOrderDomain) RefusalToSend(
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
	case !now.Before(c.order.ExpiresAt):
		reason = "訊號已經過時，沒有下單"
	default:
		return c, false
	}

	// A reverse whose close already went through did something real; saying it gave up would hide that the bot is now
	// flat.
	if c.order.CloseDone && !c.order.ClosePositionVanished {
		return c.withOpenFailure(reason, now), true
	}

	return c.settledAs(ContractAutoOrderAbandoned, reason, now), true
}

// CloseOrderFor closes no more than the bot opened and no more than the venue still holds on that side; false means
// nothing is left to close.
func (c ContractAutoOrderDomain) CloseOrderFor(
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
		Symbol: c.order.Symbol, Side: side, Quantity: quantity, ReduceOnly: true,
		ClientOrderID: c.CloseClientOrderID(),
	}, true
}

// ProtectiveClientIDsOf are the orders guarding the bot's position, which are taken down before it is closed.
func (c ContractAutoOrderDomain) ProtectiveClientIDsOf(botPosition AutoOrderPositionVo) []string {
	clientIDs := []string{}
	for _, clientID := range []string{botPosition.StopLossClientID, botPosition.TakeProfitClientID} {
		if clientID != "" {
			clientIDs = append(clientIDs, clientID)
		}
	}

	return clientIDs
}

func (c ContractAutoOrderDomain) CloseClientOrderID() string {
	return c.clientOrderID("close")
}

func (c ContractAutoOrderDomain) OpenClientOrderID() string {
	return c.clientOrderID("open")
}

// AfterClose leaves the bot flat whatever was filled, since it closed everything of its own the venue still held.
func (c ContractAutoOrderDomain) AfterClose(
	botPosition AutoOrderPositionVo, fill ContractOrderFillVo,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	c.order.CloseDone = true
	c.order.ClosedDirection = string(botPosition.Direction)
	c.order.ClosedQuantity = decimal.NewNullDecimal(fill.ExecutedQuantity)
	c.order.CloseAveragePrice = decimal.NewNullDecimal(fill.AveragePrice)

	return c, AutoOrderPositionVo{}
}

// AfterCloseVanished is a close that found nothing left at the venue, most likely because a protective order already
// fired.
func (c ContractAutoOrderDomain) AfterCloseVanished(
	botPosition AutoOrderPositionVo,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	c.order.CloseDone = true
	c.order.ClosedDirection = string(botPosition.Direction)
	c.order.ClosePositionVanished = true

	return c, AutoOrderPositionVo{}
}

// EntryOrder is the limit order that opens the target side, priced the tolerance away from the reference and rounded to
// the tick toward the reference, so the tolerance is never exceeded. False means the contract has no tick size to round
// to.
func (c ContractAutoOrderDomain) EntryOrder(tickSize decimal.Decimal) (ContractLimitOrderVo, bool) {
	if !tickSize.IsPositive() {
		return ContractLimitOrderVo{}, false
	}

	order := c.order
	tolerance := order.EntrySlippageTolerancePercentage.Div(decimal.NewFromInt(100))
	side := ContractOrderSideBuy
	price := order.ReferencePrice.Decimal.Mul(decimal.NewFromInt(1).Add(tolerance)).Div(tickSize).Floor().Mul(tickSize)
	if position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort {
		side = ContractOrderSideSell
		price = order.ReferencePrice.Decimal.Mul(decimal.NewFromInt(1).Sub(tolerance)).Div(tickSize).Ceil().Mul(tickSize)
	}

	return ContractLimitOrderVo{
		Symbol: order.Symbol, Side: side, Quantity: order.OpenQuantity.Decimal, Price: price,
		ClientOrderID: c.OpenClientOrderID(),
	}, true
}

// SettledWithoutTickSize ends an order whose entry limit cannot be rounded to a price the venue accepts.
func (c ContractAutoOrderDomain) SettledWithoutTickSize(now time.Time) ContractAutoOrderDomain {
	return c.withOpenFailure("這個合約標的還沒有價格跳動單位，無法掛限價進場單，不下單", now)
}

// AfterEntryPlaced records the entry order the venue now holds; the bot holds nothing more until it fills.
func (c ContractAutoOrderDomain) AfterEntryPlaced(
	entryOrder ContractLimitOrderVo, state ContractOrderStateVo, now time.Time,
) ContractAutoOrderDomain {
	placedAt := now.UTC()
	c.order.EntryPlacedAt = &placedAt
	c.order.EntryLimitPrice = decimal.NewNullDecimal(entryOrder.Price)
	c.order.EntryExchangeOrderID = state.ExchangeOrderID
	c.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)
	c.order.EntryStatus = string(ContractEntryWorking)

	return c
}

// ShouldWithdrawEntryAt is whether a working entry order must come down: its fill window is over, a newer conclusion is
// waiting, or the owner pulled a brake. An entry that has not filled is an order not yet carried out, and pulling a
// brake means none should be.
func (c ContractAutoOrderDomain) ShouldWithdrawEntryAt(
	now time.Time, laterOrderQueued bool, botRunning bool, autoOrderEnabled bool,
) bool {
	deadline := c.order.EntryFillDeadline

	return laterOrderQueued || !botRunning || !autoOrderEnabled || deadline == nil || !now.Before(*deadline)
}

// AwaitingEntry hands a working entry order back to wait, keeping what it has filled so far for the round's history.
func (c ContractAutoOrderDomain) AwaitingEntry(state ContractOrderStateVo, now time.Time) ContractAutoOrderDomain {
	c.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)

	return c.waitingUntil(now.Add(contractAutoOrderEntryCheckWait))
}

// ResolveEntry closes the book on an entry order that will execute no more: what it filled is the bot's position,
// guarded as any open is. An entry that filled nothing settles the order as unfilled, and true says so.
func (c ContractAutoOrderDomain) ResolveEntry(
	botPosition AutoOrderPositionVo, state ContractOrderStateVo, tickSize decimal.Decimal, now time.Time,
) (ContractAutoOrderDomain, AutoOrderPositionVo, bool) {
	c.order.EntryExecutedQuantity = decimal.NewNullDecimal(state.ExecutedQuantity)

	if !state.ExecutedQuantity.IsPositive() {
		c.order.EntryStatus = string(ContractEntryUnfilled)
		if c.order.CloseDone && !c.order.ClosePositionVanished {
			return c.withOpenFailure(contractAutoOrderUnfilledReason, now), botPosition, true
		}

		return c.settledAs(ContractAutoOrderUnfilled, contractAutoOrderUnfilledReason, now), botPosition, true
	}

	c.order.EntryStatus = string(ContractEntryFilled)
	if state.ExecutedQuantity.LessThan(c.order.OpenQuantity.Decimal) {
		c.order.EntryStatus = string(ContractEntryPartiallyFilled)
	}

	filled, filledPosition := c.AfterOpen(botPosition, ContractOrderFillVo{
		ExecutedQuantity: state.ExecutedQuantity, AveragePrice: state.AveragePrice,
	}, tickSize, now)

	return filled, filledPosition, false
}

// EntrySlippagePercentage is how far the entry fill sits from the reference price, positive when it cost the owner;
// false until the entry filled something.
func (c ContractAutoOrderDomain) EntrySlippagePercentage() (decimal.Decimal, bool) {
	order := c.order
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
func (c ContractAutoOrderDomain) OpenLeverage() int {
	return int(c.order.Leverage.IntPart())
}

// AfterOpen works the stop and target out from the actual fill, so the distances the owner set are measured from where
// he really got in.
func (c ContractAutoOrderDomain) AfterOpen(
	botPosition AutoOrderPositionVo, fill ContractOrderFillVo, tickSize decimal.Decimal, now time.Time,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	order := c.order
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

	c.order = order

	return c, AutoOrderPositionVo{
		Direction: position.TargetPositionVo(order.TargetPosition), Quantity: fill.ExecutedQuantity,
		StopLossClientID: botPosition.StopLossClientID, TakeProfitClientID: botPosition.TakeProfitClientID,
	}
}

// ProtectiveOrders lists the stop and target to place, each only when its distance was set; they close the opened
// quantity and never open the other way.
func (c ContractAutoOrderDomain) ProtectiveOrders() []ContractProtectiveOrderVo {
	order := c.order
	side := ContractOrderSideSell
	if position.TargetPositionVo(order.TargetPosition) == position.TargetPositionShort {
		side = ContractOrderSideBuy
	}

	protectiveOrders := []ContractProtectiveOrderVo{}
	if order.StopLossPrice.Valid {
		protectiveOrders = append(protectiveOrders, ContractProtectiveOrderVo{
			Symbol: order.Symbol, Side: side, Kind: ContractProtectiveOrderStopLoss,
			TriggerPrice: order.StopLossPrice.Decimal, Quantity: order.OpenedQuantity.Decimal,
			ClientOrderID: c.clientOrderID("sl"),
		})
	}
	if order.TakeProfitPrice.Valid {
		protectiveOrders = append(protectiveOrders, ContractProtectiveOrderVo{
			Symbol: order.Symbol, Side: side, Kind: ContractProtectiveOrderTakeProfit,
			TriggerPrice: order.TakeProfitPrice.Decimal, Quantity: order.OpenedQuantity.Decimal,
			ClientOrderID: c.clientOrderID("tp"),
		})
	}

	return protectiveOrders
}

// MayKeepTryingProtectionAt is whether a protective order that could not get through is still worth another attempt
// rather than handing it to the owner.
func (c ContractAutoOrderDomain) MayKeepTryingProtectionAt(now time.Time) bool {
	openedAt := c.order.OpenedAt
	if openedAt == nil {
		return false
	}

	return now.Before(openedAt.Add(contractAutoOrderProtectionWindow))
}

// AfterProtection records which protective orders are in place and hands their ids to the bot's position, so its next
// close takes them down. An unconfirmed one counts as missing, since the owner cannot rely on it, but its id is kept
// too: if the venue did take it, the next close must still take it down.
func (c ContractAutoOrderDomain) AfterProtection(
	botPosition AutoOrderPositionVo, placed map[ContractProtectiveOrderKindVo]bool,
	unconfirmed map[ContractProtectiveOrderKindVo]bool,
) (ContractAutoOrderDomain, AutoOrderPositionVo) {
	order := c.order
	order.StopLossPlaced = order.StopLossPrice.Valid && placed[ContractProtectiveOrderStopLoss]
	order.TakeProfitPlaced = order.TakeProfitPrice.Valid && placed[ContractProtectiveOrderTakeProfit]
	order.ProtectionMissing = (order.StopLossPrice.Valid && !order.StopLossPlaced) ||
		(order.TakeProfitPrice.Valid && !order.TakeProfitPlaced)
	order.ProtectionDone = true

	botPosition.StopLossClientID = ""
	if order.StopLossPlaced || (order.StopLossPrice.Valid && unconfirmed[ContractProtectiveOrderStopLoss]) {
		botPosition.StopLossClientID = c.clientOrderID("sl")
	}
	botPosition.TakeProfitClientID = ""
	if order.TakeProfitPlaced || (order.TakeProfitPrice.Valid && unconfirmed[ContractProtectiveOrderTakeProfit]) {
		botPosition.TakeProfitClientID = c.clientOrderID("tp")
	}

	c.order = order

	return c, botPosition
}

// Rescheduled hands the order back to wait, so whichever replica takes it next asks the venue before sending anything
// again.
func (c ContractAutoOrderDomain) Rescheduled(now time.Time) ContractAutoOrderDomain {
	c.order.AttemptCount++

	return c.waitingUntil(now.Add(contractAutoOrderRetryWait))
}

// waitingUntil releases the claim and leaves the order ready for whichever replica looks next after nextAttemptAt.
func (c ContractAutoOrderDomain) waitingUntil(nextAttemptAt time.Time) ContractAutoOrderDomain {
	c.order.Status = string(ContractAutoOrderReady)
	c.order.NextAttemptAt = nextAttemptAt.UTC()
	c.order.ClaimedBy = ""
	c.order.ClaimedUntil = nil

	return c
}

// Settled ends an order that reached NextStep's settle: everything it set out to do is done, or there was nothing it
// could do.
func (c ContractAutoOrderDomain) Settled(botPosition AutoOrderPositionVo, now time.Time) ContractAutoOrderDomain {
	order := c.order
	target := position.TargetPositionVo(order.TargetPosition)

	if !order.CloseDone && !order.OpenDone {
		if !c.isFlat(botPosition) && botPosition.Direction == target {
			return c.settledAs(ContractAutoOrderNotPlaced,
				fmt.Sprintf("已經持有%s倉，不加倉", c.directionInWords(target)), now)
		}
		if c.isFlat(botPosition) && target == position.TargetPositionFlat {
			return c.settledAs(ContractAutoOrderNotPlaced, "沒有自動開出的倉位，不需要平倉", now)
		}
	}

	if target != position.TargetPositionFlat && !order.OpenDone {
		if reason, refused := c.openRefusal(); refused {
			return c.withOpenFailure(reason, now)
		}
	}

	vanishedNote := ""
	if order.ClosePositionVanished {
		vanishedNote = "幣安上已沒有這筆倉位（可能已觸發止損或止盈）"
	}
	if !order.OpenDone && order.ClosePositionVanished {
		return c.settledAs(ContractAutoOrderNotPlaced, vanishedNote, now)
	}

	return c.settledAs(ContractAutoOrderFilled, vanishedNote, now)
}

// SettledByFailure ends the order on the venue's refusal and says which of the owner's bots must have auto order
// switched off: all of them, only contract bots, or none.
func (c ContractAutoOrderDomain) SettledByFailure(
	call ContractOrderCallVo, now time.Time,
) (ContractAutoOrderDomain, AutoOrderSwitchOffVo) {
	switch call.Failure {
	case ContractOrderFailureKeyRejected:
		return c.withOpenFailure(
				"幣安不接受你的交易金鑰，已關掉你所有機器人的自動下單，請重存金鑰", now),
			AutoOrderSwitchOffVo{IsNeeded: true, MarketDataKinds: []string{}}
	case ContractOrderFailureNoContractPermission:
		return c.withOpenFailure(
				"你的幣安交易金鑰沒有合約交易權限，已關掉你所有合約機器人的自動下單，請到幣安開權限後重存金鑰", now),
			AutoOrderSwitchOffVo{IsNeeded: true, MarketDataKinds: []string{string(market.MarketDataKindContractKCandle)}}
	case ContractOrderFailureInsufficientBalance:
		return c.withOpenFailure("餘額不足", now), AutoOrderSwitchOffVo{}
	case ContractOrderFailureVenueRefused:
		return c.withOpenFailure("交易所不收這一筆："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
	case ContractOrderFailureAccountSettingRefused:
		return c.withOpenFailure("幣安帳戶設定不符："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
	}

	return c.withOpenFailure("幣安拒絕："+call.ExchangeMessage, now), AutoOrderSwitchOffVo{}
}

// SettledInHedgeMode ends an order on an account holding long and short separately, which the bot's single-position
// acts do not fit.
func (c ContractAutoOrderDomain) SettledInHedgeMode(now time.Time) ContractAutoOrderDomain {
	return c.withOpenFailure("請先在幣安把持倉模式改成單向持倉", now)
}

// SettledWithoutKey ends an order whose owner no longer has a key that may trade contracts, so nothing at the venue can
// be asked or cancelled any more.
func (c ContractAutoOrderDomain) SettledWithoutKey(now time.Time) ContractAutoOrderDomain {
	return c.withOpenFailure("沒有可交易合約的幣安交易金鑰", now)
}

// SettledUnsealable ends an order whose trading key this system cannot open, which no retry would fix.
func (c ContractAutoOrderDomain) SettledUnsealable(now time.Time) ContractAutoOrderDomain {
	return c.withOpenFailure("系統目前無法開啟你的幣安交易金鑰", now)
}

// ToResultDto names the act from what was done, so a reverse reads as one act rather than two.
func (c ContractAutoOrderDomain) ToResultDto() ContractAutoOrderResultDto {
	resultDto := c.order.ToResultDto(c.ActionInWords())
	if slippage, hasSlippage := c.EntrySlippagePercentage(); hasSlippage {
		resultDto.EntrySlippagePercentage = &slippage
	}

	return resultDto
}

// ActionInWords is the act the order carried out, or the one it meant to when it did nothing.
func (c ContractAutoOrderDomain) ActionInWords() string {
	order := c.order
	target := position.TargetPositionVo(order.TargetPosition)
	closedSomething := order.CloseDone && !order.ClosePositionVanished

	switch {
	case closedSomething && order.OpenDone:
		return "反手做" + c.directionInWords(target)
	case order.OpenDone:
		return "做" + c.directionInWords(target)
	case closedSomething:
		return "平" + c.directionInWords(position.TargetPositionVo(order.ClosedDirection))
	case target == position.TargetPositionFlat:
		return "平倉"
	}

	return "做" + c.directionInWords(target)
}

// MissingProtectionInWords names the protective orders that should be in place and are not; empty when nothing is
// missing.
func (c ContractAutoOrderDomain) MissingProtectionInWords() string {
	order := c.order
	missing := []string{}
	if order.StopLossPrice.Valid && !order.StopLossPlaced {
		missing = append(missing, "止損")
	}
	if order.TakeProfitPrice.Valid && !order.TakeProfitPlaced {
		missing = append(missing, "止盈")
	}

	return strings.Join(missing, "與")
}

func (c ContractAutoOrderDomain) Outcome() ContractAutoOrderOutcomeVo {
	return ContractAutoOrderOutcomeVo(c.order.Outcome)
}

// withOpenFailure keeps a reverse honest: when the close already went through, the order is partly done and says so.
// An entry order still working when the order ends this way may rest at the venue with nobody to cancel it, so the
// owner is told to.
func (c ContractAutoOrderDomain) withOpenFailure(reason string, now time.Time) ContractAutoOrderDomain {
	order := c.order
	if order.EntryStatus == string(ContractEntryWorking) {
		reason += "；進場單可能還掛在幣安上，請自己到幣安撤單"
	}
	if order.CloseDone && !order.ClosePositionVanished && !order.OpenDone {
		return c.settledAs(ContractAutoOrderPartiallyDone,
			fmt.Sprintf("已平倉，但做%s沒開成：%s",
				c.directionInWords(position.TargetPositionVo(order.TargetPosition)), reason), now)
	}

	return c.settledAs(ContractAutoOrderNotPlaced, reason, now)
}

func (c ContractAutoOrderDomain) settledAs(
	outcome ContractAutoOrderOutcomeVo, reason string, now time.Time,
) ContractAutoOrderDomain {
	settledAt := now.UTC()
	c.order.Status = string(ContractAutoOrderSettled)
	c.order.Outcome = string(outcome)
	c.order.Reason = reason
	c.order.ClaimedBy = ""
	c.order.ClaimedUntil = nil
	c.order.SettledAt = &settledAt

	return c
}

// openRefusal is why the target side cannot be opened at all: nothing the venue would accept, or a leverage the venue
// cannot be set to.
func (c ContractAutoOrderDomain) openRefusal() (string, bool) {
	order := c.order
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

func (c ContractAutoOrderDomain) isFlat(botPosition AutoOrderPositionVo) bool {
	return (botPosition.Direction != position.TargetPositionLong && botPosition.Direction != position.TargetPositionShort) ||
		!botPosition.Quantity.IsPositive()
}

func (c ContractAutoOrderDomain) clientOrderID(step string) string {
	return fmt.Sprintf("%s%d-%s", contractAutoOrderClientIDPrefix, c.order.ID, step)
}

func (c ContractAutoOrderDomain) directionInWords(direction position.TargetPositionVo) string {
	if direction == position.TargetPositionShort {
		return "空"
	}

	return "多"
}
