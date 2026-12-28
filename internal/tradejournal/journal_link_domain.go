package tradejournal

import (
	"net/url"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

// TradeJournalLinkDomain decides whether a round's message invites the person to record the trade, and which journal the link opens.
type TradeJournalLinkDomain struct {
	round strategybot.StrategyBotRoundDto
}

func NewTradeJournalLinkDomain(round strategybot.StrategyBotRoundDto) TradeJournalLinkDomain {
	return TradeJournalLinkDomain{round: round}
}

// IsOffered for a contract round that suggests a position the venue would take, and for every spot buy or exit.
func (linkDomain TradeJournalLinkDomain) IsOffered() bool {
	if !linkDomain.isContract() {
		verdict := strategybot.StrategyBotRoundResultVo(linkDomain.round.Verdict)

		return verdict == strategybot.StrategyBotRoundResultBuy || verdict == strategybot.StrategyBotRoundResultSell
	}

	positionPlan := linkDomain.round.PositionPlan
	direction := position.PositionDirectionVo(positionPlan.Direction)

	return linkDomain.round.HasPositionPlan && positionPlan.Affordable && !positionPlan.HasVenueRefusal &&
		(direction == position.PositionDirectionLong || direction == position.PositionDirectionShort)
}

func (linkDomain TradeJournalLinkDomain) UrlFor(frontendBaseUrl string, identifier string) string {
	journalPath := "/spot-trade-journal/new"
	if linkDomain.isContract() {
		journalPath = "/contract-trade-journal/new"
	}

	return frontendBaseUrl + journalPath + "?journalLink=" + url.QueryEscape(identifier)
}

func (linkDomain TradeJournalLinkDomain) isContract() bool {
	return linkDomain.round.MarketDataKind == string(market.MarketDataKindContractKCandle)
}
