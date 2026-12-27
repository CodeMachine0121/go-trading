package strategybot

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SuggestedPositionDomain is the position a round suggests, as its message words it and its auto order opens it, so the two never disagree.
type SuggestedPositionDomain struct {
	positionPlan PositionPlanDto
	isSuggested  bool
	hasCapital   bool
	isOnContract bool
}

func NewSuggestedPositionDomain(round StrategyBotRoundDto) SuggestedPositionDomain {
	return SuggestedPositionDomain{
		positionPlan: round.PositionPlan,
		isSuggested:  round.HasPositionPlan,
		hasCapital:   round.PositionPlanSettings.Capital.IsPositive(),
		isOnContract: NewStrategyBotMarketDomain(round.MarketDataKind, round.ContractTradingMode).IsContract(),
	}
}

// IsOpenable is false when nothing is suggested, the capital cannot carry it, or the venue would refuse it.
func (suggestedPosition SuggestedPositionDomain) IsOpenable() bool {
	return suggestedPosition.isSuggested && suggestedPosition.positionPlan.Affordable &&
		!suggestedPosition.positionPlan.HasVenueRefusal
}

// SizeLines say how much to put down, or why nothing can be. They are empty when the round suggests no position, which keeps the message as it was before position plans.
func (suggestedPosition SuggestedPositionDomain) SizeLines() []string {
	if !suggestedPosition.isSuggested {
		return nil
	}

	positionPlan := suggestedPosition.positionPlan

	// Labelled a suggestion in the heading so nobody reads the figures as a placed order.
	lines := []string{"", "📐 建議部位（這個系統不下單）"}

	// A share below the whole capital is named first, so a smaller stake than the owner typed is explained.
	if positionPlan.PartiallyAllocated {
		lines = append(lines, fmt.Sprintf("　・資金分配 %s%%：總金額 %s 中的 %s",
			positionPlan.AllocationPercentage.String(), positionPlan.TotalCapital.String(),
			positionPlan.AllocatedCapital.String()))
	}

	switch {
	case !positionPlan.Affordable:
		return append(lines, fmt.Sprintf("　・%s", suggestedPosition.shortfallInWords()))
	case suggestedPosition.isOnContract:
		// Contract orders show both margin and notional: one is typed, the other is the exposure.
		lines = append(lines, fmt.Sprintf("　・保證金 %s（%s 倍槓桿，名目 %s）",
			positionPlan.Stake.String(), positionPlan.Leverage.String(), positionPlan.Notional.String()))
	default:
		lines = append(lines, fmt.Sprintf("　・開倉金額 %s", positionPlan.Stake.String()))
	}

	if positionPlan.HasVenueRefusal {
		return append(lines, fmt.Sprintf("　・%s", suggestedPosition.venueRefusalInWords()))
	}

	return lines
}

// ExitLines say how much is bought and where to get out. Only the figures that were asked for are said.
func (suggestedPosition SuggestedPositionDomain) ExitLines() []string {
	positionPlan := suggestedPosition.positionPlan
	lines := []string{}

	if positionPlan.HasQuantity {
		lines = append(lines, fmt.Sprintf("　・數量 %s", positionPlan.Quantity.String()))
	}

	// Exit sides are spelled out because a bare price doesn't say which side it's on, and shorts swap them.
	stopSide, targetSide := "往下", "往上"
	if positionPlan.Direction == string(position.PositionDirectionShort) {
		stopSide, targetSide = "往上", "往下"
	}

	if positionPlan.HasStopLoss {
		lines = append(lines, fmt.Sprintf("　・止損 %s（%s，虧 %s）",
			positionPlan.StopLossPrice.String(), stopSide, positionPlan.LossAtStop.String()))
	}

	if positionPlan.HasTakeProfit {
		lines = append(lines, fmt.Sprintf("　・止盈 %s（%s，賺 %s）",
			positionPlan.TakeProfitPrice.String(), targetSide, positionPlan.GainAtTarget.String()))
	}

	if positionPlan.HasLiquidationPrice {
		basis := ""
		if positionPlan.LiquidationFromSmallestTier {
			basis = "，用最小那一級估算"
		}

		return append(lines, fmt.Sprintf("　・預估強平價 %s（%s%s）",
			positionPlan.LiquidationPrice.String(), stopSide, basis))
	}

	if positionPlan.CannotBeLiquidated {
		return append(lines, "　・這個槓桿下不會被強制平倉")
	}

	return lines
}

// FundingLines estimate from the last settled rate, since the venue sets the next one; a spot position pays none.
func (suggestedPosition SuggestedPositionDomain) FundingLines() []string {
	positionPlan := suggestedPosition.positionPlan
	if !positionPlan.ForContract {
		return nil
	}

	if !positionPlan.HasFundingRate {
		return []string{"　・資金費率：還沒有資金費率紀錄"}
	}

	every := "每次結算"
	if positionPlan.FundingIntervalHours > 0 {
		every = fmt.Sprintf("每 %d 小時", positionPlan.FundingIntervalHours)
	}

	settlement := "不付也不收"
	switch {
	case positionPlan.FundingPayment.IsPositive():
		settlement = fmt.Sprintf("約付 %s", positionPlan.FundingPayment.String())
	case positionPlan.FundingPayment.IsNegative():
		settlement = fmt.Sprintf("約收 %s", positionPlan.FundingPayment.Neg().String())
	}

	return []string{fmt.Sprintf("　・資金費率 %s%%（最近一次結算）：%s%s（估算）",
		positionPlan.FundingRate.Mul(strategyBotHundredPercent).String(), every, settlement)}
}

// WarningLines say what the figures alone would hide.
func (suggestedPosition SuggestedPositionDomain) WarningLines() []string {
	positionPlan := suggestedPosition.positionPlan
	lines := []string{}

	if positionPlan.LacksTradingSpecification {
		lines = append(lines, "　⚠️ 這個合約標的還沒有交易規格：數字未照交易所規則取整，也估不出強平價")
	}

	// Without a liquidation price the rough rule ignores maintenance margin, and says so.
	switch {
	case positionPlan.LiquidatesBeforeStop && positionPlan.HasLiquidationPrice:
		lines = append(lines, "　⚠️ 止損比預估強平價還遠：還沒到止損就會先被強制平倉")
	case positionPlan.LiquidatesBeforeStop:
		lines = append(lines, "　⚠️ 止損距離乘上槓桿已達 100%：還沒到止損就會先被強制平倉（未計維持保證金）")
	}

	// Replays only honour exits when given the distances, so remind the reader to fill them in.
	if positionPlan.HasStopLoss || positionPlan.HasTakeProfit {
		lines = append(lines, "　⚠️ 回測要算進止損止盈，重演時把這兩個距離填上")
	}

	return lines
}

// OpenQuantity is what an auto order opens: the suggested quantity, only when the venue would accept it. Every other case names why nothing is opened, in the words the message uses.
func (suggestedPosition SuggestedPositionDomain) OpenQuantity() (decimal.Decimal, bool, string) {
	positionPlan := suggestedPosition.positionPlan

	switch {
	case !suggestedPosition.hasCapital:
		return decimal.Zero, false, "沒有部位規劃，不下單"
	case !suggestedPosition.isSuggested:
		return decimal.Zero, false, "這一輪算不出建議部位，不下單"
	case !positionPlan.Affordable:
		return decimal.Zero, false, fmt.Sprintf("%s，不下單", suggestedPosition.shortfallInWords())
	case positionPlan.HasVenueRefusal:
		return decimal.Zero, false, suggestedPosition.venueRefusalInWords()
	case !positionPlan.HasQuantity || !positionPlan.Quantity.IsPositive():
		return decimal.Zero, false, "這個合約標的還沒有交易規格，算不出下單數量，不下單"
	default:
		return positionPlan.Quantity, true, ""
	}
}

// shortfallInWords tells a symbol's share that is too small from a whole capital that is.
func (suggestedPosition SuggestedPositionDomain) shortfallInWords() string {
	if suggestedPosition.positionPlan.PartiallyAllocated {
		return fmt.Sprintf("這個標的分到的資金不足，押不下 %s", suggestedPosition.positionPlan.Stake.String())
	}

	return fmt.Sprintf("部位資金不足，押不下 %s", suggestedPosition.positionPlan.Stake.String())
}

func (suggestedPosition SuggestedPositionDomain) venueRefusalInWords() string {
	refusal := suggestedPosition.positionPlan.VenueRefusal

	switch position.ContractOrderRefusalReasonVo(refusal.Reason) {
	case position.ContractOrderRefusalBelowMinimumQuantity:
		return fmt.Sprintf("交易所不收這一筆：數量 %s 低於最小下單量 %s",
			refusal.Quantity.String(), refusal.MinimumQuantity.String())
	case position.ContractOrderRefusalBelowMinimumNotional:
		return fmt.Sprintf("交易所不收這一筆：名目 %s 低於最小名目 %s",
			refusal.Notional.String(), refusal.MinimumNotional.String())
	default:
		return fmt.Sprintf("交易所不收這一筆：名目 %s 那一級最高只能開 %d 倍",
			refusal.Notional.String(), refusal.TierMaximumLeverage)
	}
}
