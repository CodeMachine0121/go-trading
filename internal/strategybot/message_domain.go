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
	round             StrategyBotRoundDto
	market            StrategyBotMarketDomain
	suggestedPosition SuggestedPositionDomain
}

func NewStrategyBotMessageDomain(round StrategyBotRoundDto) StrategyBotMessageDomain {
	return StrategyBotMessageDomain{
		round:             round,
		market:            NewStrategyBotMarketDomain(round.MarketDataKind, round.ContractTradingMode),
		suggestedPosition: NewSuggestedPositionDomain(round),
	}
}

// Text ends with the round's number, so a message sent twice after a replica died mid-send reads as the same round, not a second signal.
func (messageDomain StrategyBotMessageDomain) Text() string {
	lines := []string{}
	if messageDomain.round.ReturnsToHold {
		// No price, plan or journal link, since nothing is to be done.
		lines = append(lines,
			messageDomain.headline(position.NewSignalDomain(position.SignalHold), "回到持有"), "",
			"買入條件與賣出條件都不成立，這個標的回到持有；之後連續的持有不再通知。")
	} else {
		verdict := position.NewSignalDomain(position.SignalVo(messageDomain.round.Verdict))
		lines = append(lines, messageDomain.headline(verdict, messageDomain.market.HeadlineVerb(verdict)), "")
		lines = append(lines, messageDomain.market.ConditionLines(messageDomain.round)...)
		lines = append(lines, messageDomain.suggestedPosition.SizeLines()...)
	}

	if !messageDomain.round.ReturnsToHold && messageDomain.suggestedPosition.IsOpenable() {
		lines = append(lines, messageDomain.suggestedPosition.ExitLines()...)
		lines = append(lines, messageDomain.suggestedPosition.FundingLines()...)
		lines = append(lines, messageDomain.suggestedPosition.WarningLines()...)
	}

	// The scripts are always quoted in their own words so readers can trace the conclusion.
	lines = append(lines, "", "📊 各來源怎麼說")
	for _, sourceSignal := range messageDomain.round.SourceSignals {
		lines = append(lines, fmt.Sprintf("　・%s（%s）：%s", sourceSignal.Label, sourceSignal.AggregationInterval,
			position.NewSignalDomain(position.SignalVo(sourceSignal.Signal)).InWords()))
	}

	if !messageDomain.round.ReturnsToHold && messageDomain.round.JournalLinkUrl != "" {
		lines = append(lines, "", fmt.Sprintf("📝 記到交易日誌：%s", messageDomain.round.JournalLinkUrl))
	}

	if messageDomain.round.RunNumber > 0 {
		lines = append(lines, "", fmt.Sprintf("🔖 Run %d", messageDomain.round.RunNumber))
	}

	return strings.Join(lines, "\n")
}

// headline has a coloured mark that supplements, never replaces, the written act.
func (messageDomain StrategyBotMessageDomain) headline(signal position.SignalDomain, act string) string {
	return fmt.Sprintf("%s【%s】%s · %s", messageDomain.market.HeadlineMark(signal), act,
		messageDomain.round.BotName, messageDomain.market.SymbolLabel(messageDomain.round.Symbol))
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
	notifications := StrategyBotNotificationsDto{NotifiesBuy: true, NotifiesSell: true, NotifiesHold: false}
	if retained != nil {
		notifications = *retained
	}
	if declared.Buy != nil {
		notifications.NotifiesBuy = *declared.Buy
	}
	if declared.Sell != nil {
		notifications.NotifiesSell = *declared.Sell
	}
	if declared.Hold != nil {
		notifications.NotifiesHold = *declared.Hold
	}

	return StrategyBotNotificationDomain{notifications: notifications}
}

// NotifiesSignal answers for a buy or sell the round decided to send.
func (notificationDomain StrategyBotNotificationDomain) NotifiesSignal(signal position.SignalVo) bool {
	switch signal {
	case position.SignalBuy:
		return notificationDomain.notifications.NotifiesBuy
	case position.SignalSell:
		return notificationDomain.notifications.NotifiesSell
	default:
		return false
	}
}

// NotifiesHold answers for a watched symbol returning to holding.
func (notificationDomain StrategyBotNotificationDomain) NotifiesHold() bool {
	return notificationDomain.notifications.NotifiesHold
}

func (notificationDomain StrategyBotNotificationDomain) ToDto() StrategyBotNotificationsDto {
	return notificationDomain.notifications
}
