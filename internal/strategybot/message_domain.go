package strategybot

import (
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// strategyBotMessageTimeLayout names UTC explicitly because readers are in other timezones.
const strategyBotMessageTimeLayout = "2006-01-02 15:04 UTC"

// StrategyBotMessageDomain writes one round as a message: the first line (signal, bot, symbol) is what a phone notification shows, and the labelled "各來源怎麼說" block keeps sources' own buy/sell/hold from reading as a contradiction of the headline.
type StrategyBotMessageDomain struct {
	round  StrategyBotRoundDto
	market StrategyBotMarketDomain
}

func NewStrategyBotMessageDomain(round StrategyBotRoundDto) StrategyBotMessageDomain {
	return StrategyBotMessageDomain{
		round:  round,
		market: NewStrategyBotMarketDomain(round.MarketDataKind, round.ContractTradingMode),
	}
}

func (strategyBotMessageDomain StrategyBotMessageDomain) Text() string {
	if strategyBotMessageDomain.round.ReturnsToHold {
		return strategyBotMessageDomain.returnToHoldText()
	}

	verdict := position.NewSignalDomain(position.SignalVo(strategyBotMessageDomain.round.Verdict))

	market := strategyBotMessageDomain.market

	// The coloured mark supplements, never replaces, the written act.
	lines := []string{
		fmt.Sprintf("%s【%s】%s · %s",
			market.HeadlineMark(verdict),
			market.HeadlineVerb(verdict),
			strategyBotMessageDomain.round.BotName,
			market.SymbolLabel(strategyBotMessageDomain.round.Symbol)),
		"",
	}

	// Contract bots state the trading mode because the same sell is a reversal under one mode and a close under another.
	if tradingModeInWords := market.TradingModeInWords(); tradingModeInWords != "" {
		lines = append(lines, fmt.Sprintf("⚙️ 交易模式 %s", tradingModeInWords))
	}

	// A missing price is stated explicitly: it means the judged candles are older than the newest stored one.
	candleWords := market.ReferenceCandleWords()

	if strategyBotMessageDomain.round.HasReference {
		lines = append(lines,
			fmt.Sprintf("💰 參考價 %s", strategyBotMessageDomain.round.ReferencePrice.String()),
			// On its own line so a phone wrap doesn't split it mid-meaning.
			fmt.Sprintf("　　%s 那一根一分鐘%s的收盤價",
				strategyBotMessageDomain.round.ReferenceTime.UTC().Format(strategyBotMessageTimeLayout),
				candleWords))
	} else {
		lines = append(lines, fmt.Sprintf("💰 參考價 目前讀不到這個交易標的的最新%s", candleWords))
	}

	lines = append(lines, strategyBotMessageDomain.positionPlanLines()...)
	lines = append(lines, strategyBotMessageDomain.sourceLines()...)

	if strategyBotMessageDomain.round.JournalLinkUrl != "" {
		lines = append(lines, "", fmt.Sprintf("📝 記到交易日誌：%s", strategyBotMessageDomain.round.JournalLinkUrl))
	}

	lines = append(lines, strategyBotMessageDomain.runNumberLines()...)

	return strings.Join(lines, "\n")
}

// returnToHoldText is the one-off message for a symbol back to holding: same headline shape, no price, plan or journal link, since nothing is to be done.
func (strategyBotMessageDomain StrategyBotMessageDomain) returnToHoldText() string {
	lines := []string{
		fmt.Sprintf("%s【回到持有】%s · %s",
			strategyBotMessageDomain.market.HeadlineMark(position.NewSignalDomain(position.SignalHold)),
			strategyBotMessageDomain.round.BotName,
			strategyBotMessageDomain.market.SymbolLabel(strategyBotMessageDomain.round.Symbol)),
		"",
		"買入條件與賣出條件都不成立，這個標的回到持有；之後連續的持有不再通知。",
	}

	lines = append(lines, strategyBotMessageDomain.sourceLines()...)
	lines = append(lines, strategyBotMessageDomain.runNumberLines()...)

	return strings.Join(lines, "\n")
}

// sourceLines always quote the scripts in their own words so readers can trace the conclusion.
func (strategyBotMessageDomain StrategyBotMessageDomain) sourceLines() []string {
	lines := []string{"", "📊 各來源怎麼說"}

	for _, sourceSignal := range strategyBotMessageDomain.round.SourceSignals {
		lines = append(lines, fmt.Sprintf("　・%s（%s）：%s",
			sourceSignal.Label,
			sourceSignal.AggregationInterval,
			position.NewSignalDomain(position.SignalVo(sourceSignal.Signal)).InWords()))
	}

	return lines
}

// runNumberLines come last, so a message sent twice after a replica died mid-send reads as the same round, not a second signal.
func (strategyBotMessageDomain StrategyBotMessageDomain) runNumberLines() []string {
	if strategyBotMessageDomain.round.RunNumber <= 0 {
		return nil
	}

	return []string{"", fmt.Sprintf("🔖 Run %d", strategyBotMessageDomain.round.RunNumber)}
}

// positionPlanLines returns nothing when no position plan is set (keeping the message unchanged) and only the lines for figures that were asked for.
func (strategyBotMessageDomain StrategyBotMessageDomain) positionPlanLines() []string {
	if !strategyBotMessageDomain.round.HasPositionPlan {
		return nil
	}

	positionPlan := strategyBotMessageDomain.round.PositionPlan

	// Labelled a suggestion in the heading so nobody reads the figures as a placed order.
	lines := []string{"", "📐 建議部位（這個系統不下單）"}

	// A share below the whole capital is named first, so a smaller stake than the owner typed is explained.
	if positionPlan.PartiallyAllocated {
		lines = append(lines, fmt.Sprintf("　・資金分配 %s%%：總金額 %s 中的 %s",
			positionPlan.AllocationPercentage.String(), positionPlan.TotalCapital.String(),
			positionPlan.AllocatedCapital.String()))
	}

	if !positionPlan.Affordable && positionPlan.PartiallyAllocated {
		return append(lines, fmt.Sprintf(
			"　・這個標的分到的資金不足，押不下 %s", positionPlan.Stake.String()))
	}
	if !positionPlan.Affordable {
		return append(lines, fmt.Sprintf(
			"　・部位資金不足，押不下 %s", positionPlan.Stake.String()))
	}

	// Contract orders show both margin and notional: one is typed, the other is the exposure.
	if strategyBotMessageDomain.market.IsContract() {
		lines = append(lines, fmt.Sprintf("　・保證金 %s（%s 倍槓桿，名目 %s）",
			positionPlan.Stake.String(), positionPlan.Leverage.String(), positionPlan.Notional.String()))
	} else {
		lines = append(lines, fmt.Sprintf("　・開倉金額 %s", positionPlan.Stake.String()))
	}

	// A venue-refused order prints only the refusal, so no one tries to place its exits.
	if positionPlan.HasVenueRefusal {
		refusal := positionPlan.VenueRefusal

		switch position.ContractOrderRefusalReasonVo(refusal.Reason) {
		case position.ContractOrderRefusalBelowMinimumQuantity:
			return append(lines, fmt.Sprintf("　・交易所不收這一筆：數量 %s 低於最小下單量 %s",
				refusal.Quantity.String(), refusal.MinimumQuantity.String()))
		case position.ContractOrderRefusalBelowMinimumNotional:
			return append(lines, fmt.Sprintf("　・交易所不收這一筆：名目 %s 低於最小名目 %s",
				refusal.Notional.String(), refusal.MinimumNotional.String()))
		}

		return append(lines, fmt.Sprintf("　・交易所不收這一筆：名目 %s 那一級最高只能開 %d 倍",
			refusal.Notional.String(), refusal.TierMaximumLeverage))
	}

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
			positionPlan.StopLossPrice.String(), stopSide,
			positionPlan.LossAtStop.String()))
	}

	if positionPlan.HasTakeProfit {
		lines = append(lines, fmt.Sprintf("　・止盈 %s（%s，賺 %s）",
			positionPlan.TakeProfitPrice.String(), targetSide,
			positionPlan.GainAtTarget.String()))
	}

	if positionPlan.HasLiquidationPrice {
		basis := ""
		if positionPlan.LiquidationFromSmallestTier {
			basis = "，用最小那一級估算"
		}

		lines = append(lines, fmt.Sprintf("　・預估強平價 %s（%s%s）",
			positionPlan.LiquidationPrice.String(), stopSide, basis))
	} else if positionPlan.CannotBeLiquidated {
		lines = append(lines, "　・這個槓桿下不會被強制平倉")
	}

	// Funding is an estimate from the last settled rate; the venue sets the next one.
	if positionPlan.ForContract && !positionPlan.HasFundingRate {
		lines = append(lines, "　・資金費率：還沒有資金費率紀錄")
	} else if positionPlan.ForContract {
		every := "每次結算"
		if positionPlan.FundingIntervalHours > 0 {
			every = fmt.Sprintf("每 %d 小時", positionPlan.FundingIntervalHours)
		}

		settlement := "不付也不收"
		if positionPlan.FundingPayment.IsPositive() {
			settlement = fmt.Sprintf("約付 %s", positionPlan.FundingPayment.String())
		} else if positionPlan.FundingPayment.IsNegative() {
			settlement = fmt.Sprintf("約收 %s", positionPlan.FundingPayment.Neg().String())
		}

		lines = append(lines, fmt.Sprintf("　・資金費率 %s%%（最近一次結算）：%s%s（估算）",
			positionPlan.FundingRate.Mul(strategyBotHundredPercent).String(), every, settlement))
	}

	if positionPlan.LacksTradingSpecification {
		lines = append(lines, "　⚠️ 這個合約標的還沒有交易規格：數字未照交易所規則取整，也估不出強平價")
	}

	// Warn when the position would be liquidated before reaching its stop; without a liquidation price the rough rule ignores maintenance margin.
	if positionPlan.LiquidatesBeforeStop && positionPlan.HasLiquidationPrice {
		lines = append(lines, "　⚠️ 止損比預估強平價還遠：還沒到止損就會先被強制平倉")
	} else if positionPlan.LiquidatesBeforeStop {
		lines = append(lines,
			"　⚠️ 止損距離乘上槓桿已達 100%：還沒到止損就會先被強制平倉（未計維持保證金）")
	}

	// Replays only honour exits when given the distances, so remind the reader to fill them in.
	if positionPlan.HasStopLoss || positionPlan.HasTakeProfit {
		lines = append(lines, "　⚠️ 回測要算進止損止盈，重演時把這兩個距離填上")
	}

	return lines
}

// StrategyBotLifecycleMessageDomain writes a bot's started/stopped messages and a watched symbol's halt notice, each opening with its own bracket so they are distinguishable from round messages at a glance.
type StrategyBotLifecycleMessageDomain struct {
	botName    string
	symbols    []string
	market     StrategyBotMarketDomain
	haltReason StrategyBotHaltReasonVo
}

// NewStrategyBotLifecycleMessageDomain takes the symbols the message speaks for: all the bot watches, or the one that halted.
func NewStrategyBotLifecycleMessageDomain(
	botName string, marketDataKind string, symbols []string, haltReason StrategyBotHaltReasonVo,
) StrategyBotLifecycleMessageDomain {
	return StrategyBotLifecycleMessageDomain{
		botName: botName, symbols: symbols,
		market: NewStrategyBotMarketDomain(marketDataKind, ""), haltReason: haltReason}
}

// StartedText deliberately omits the bot's condition, which would be long and stale after the next edit.
func (messageDomain StrategyBotLifecycleMessageDomain) StartedText() string {
	if len(messageDomain.symbols) == 1 {
		return fmt.Sprintf("【已啟動】%s · %s\n它開始盯這一檔了。訊號變了才會再傳訊息給你。",
			messageDomain.botName, messageDomain.symbolsLabel())
	}

	return fmt.Sprintf("【已啟動】%s · %s\n它開始盯這 %d 檔了。哪一檔的訊號變了，才會再傳那一檔的訊息給你。",
		messageDomain.botName, messageDomain.symbolsLabel(), len(messageDomain.symbols))
}

// StoppedText includes the halt reason so a system-halted bot is noticed without opening the list.
func (messageDomain StrategyBotLifecycleMessageDomain) StoppedText() string {
	if messageDomain.haltReason != StrategyBotHaltNone {
		return fmt.Sprintf("【已停擺】%s · %s\n%s\n它已經停下來了，處理好之後要再按一次啟動。",
			messageDomain.botName, messageDomain.symbolsLabel(), messageDomain.haltReasonInWords())
	}

	if len(messageDomain.symbols) == 1 {
		return fmt.Sprintf("【已停止】%s · %s\n它不再盯這一檔了。",
			messageDomain.botName, messageDomain.symbolsLabel())
	}

	return fmt.Sprintf("【已停止】%s · %s\n它不再盯這 %d 檔了。",
		messageDomain.botName, messageDomain.symbolsLabel(), len(messageDomain.symbols))
}

// WatchedSymbolHaltedText tells the owner one symbol stopped while the rest carry on.
func (messageDomain StrategyBotLifecycleMessageDomain) WatchedSymbolHaltedText() string {
	return fmt.Sprintf("【標的停擺】%s · %s\n%s\n其他標的照常。處理好之後停止再啟動這台機器人，這一檔就會恢復。",
		messageDomain.botName, messageDomain.symbolsLabel(), messageDomain.haltReasonInWords())
}

func (messageDomain StrategyBotLifecycleMessageDomain) symbolsLabel() string {
	return messageDomain.market.SymbolsLabel(messageDomain.symbols)
}

// haltReasonInWords says what happened, not what to do, since only the owner knows which script or setting to fix.
func (messageDomain StrategyBotLifecycleMessageDomain) haltReasonInWords() string {
	switch messageDomain.haltReason {
	case StrategyBotHaltStrategyScriptUnavailable:
		return "原因：它用到的某一支策略腳本找不到了。"
	case StrategyBotHaltTradingStrategyUnavailable:
		return "原因：它用的那一份交易策略找不到了。"
	case StrategyBotHaltScriptFailed:
		return "原因：它用到的某一支策略腳本算不出來。"
	case StrategyBotHaltOrderFlowRefused:
		return "原因：它用到的某一支策略腳本要的訂單流超過一次能給的範圍（天數或價位數）。"
	case StrategyBotHaltCredentialRejected:
		return "原因：機器人金鑰不被接受。"
	case StrategyBotHaltDestinationNotFound:
		return "原因：找不到這個聊天室。"
	case StrategyBotHaltDeliveryNotConfigured:
		return "原因：Telegram 投遞設定被移除了。"
	default:
		return "原因：系統把它停下來了。"
	}
}

// StrategyBotNotificationDomain decides which conclusions send their round message; it only decides whether to speak, never what the bot concludes or does.
type StrategyBotNotificationDomain struct {
	notifications StrategyBotNotificationsDto
}

// NewStrategyBotNotificationDomain reads settings already settled, as a stored bot holds them.
func NewStrategyBotNotificationDomain(notifications StrategyBotNotificationsDto) StrategyBotNotificationDomain {
	return StrategyBotNotificationDomain{notifications: notifications}
}

// NewStrategyBotNotificationDomainSettling fills what was not said with the retained settings on a rewrite, or else the defaults: buy and sell on, hold off, as every bot behaved before the choice existed.
func NewStrategyBotNotificationDomainSettling(
	declared StrategyBotNotificationsWriteDto, retained *StrategyBotNotificationsDto,
) StrategyBotNotificationDomain {
	notifications := StrategyBotNotificationsDto{Buy: true, Sell: true, Hold: false}
	if retained != nil {
		notifications = *retained
	}
	if declared.Buy != nil {
		notifications.Buy = *declared.Buy
	}
	if declared.Sell != nil {
		notifications.Sell = *declared.Sell
	}
	if declared.Hold != nil {
		notifications.Hold = *declared.Hold
	}

	return StrategyBotNotificationDomain{notifications: notifications}
}

// NotifiesSignal answers for a buy or sell the round decided to send.
func (notificationDomain StrategyBotNotificationDomain) NotifiesSignal(signal position.SignalVo) bool {
	switch signal {
	case position.SignalBuy:
		return notificationDomain.notifications.Buy
	case position.SignalSell:
		return notificationDomain.notifications.Sell
	default:
		return false
	}
}

// NotifiesHold answers for a watched symbol returning to holding.
func (notificationDomain StrategyBotNotificationDomain) NotifiesHold() bool {
	return notificationDomain.notifications.Hold
}

func (notificationDomain StrategyBotNotificationDomain) ToDto() StrategyBotNotificationsDto {
	return notificationDomain.notifications
}
