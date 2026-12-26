package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

func aRoundSuggestingALong() strategybot.StrategyBotRoundDto {
	return strategybot.StrategyBotRoundDto{
		BotName: "BTC 趨勢跟隨", Symbol: "BTCUSDT", MarketDataKind: string(market.MarketDataKindContractKCandle),
		Verdict: string(position.SignalBuy), HasPositionPlan: true,
		PositionPlan: strategybot.PositionPlanDto{Affordable: true, Direction: "long", ForContract: true},
	}
}

func TestTradeJournalLinkDomainOffersALinkForAContractPositionOrASpotBuyOrExit(t *testing.T) {
	testCases := []struct {
		name          string
		shape         func(round *strategybot.StrategyBotRoundDto)
		expectedOffer bool
	}{
		{name: "a contract long with a suggestion", shape: func(*strategybot.StrategyBotRoundDto) {}, expectedOffer: true},
		{name: "a contract short with a suggestion", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.PositionPlan.Direction = "short"
		}, expectedOffer: true},
		{name: "a spot buy", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.MarketDataKind = string(market.MarketDataKindKCandle)
		}, expectedOffer: true},
		{name: "a spot buy with no suggestion", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.MarketDataKind = string(market.MarketDataKindKCandle)
			round.HasPositionPlan = false
			round.PositionPlan = strategybot.PositionPlanDto{}
		}, expectedOffer: true},
		{name: "a spot exit", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.MarketDataKind = string(market.MarketDataKindKCandle)
			round.Verdict = string(position.SignalSell)
			round.HasPositionPlan = false
		}, expectedOffer: true},
		{name: "a spot round saying hold", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.MarketDataKind = string(market.MarketDataKindKCandle)
			round.Verdict = string(position.SignalHold)
		}},
		{name: "a close with no suggestion", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.HasPositionPlan = false
			round.PositionPlan = strategybot.PositionPlanDto{}
		}},
		{name: "a stake the capital cannot cover", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.PositionPlan.Affordable = false
		}},
		{name: "an order the venue would refuse", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.PositionPlan.HasVenueRefusal = true
		}},
		{name: "a suggestion without a direction", shape: func(round *strategybot.StrategyBotRoundDto) {
			round.PositionPlan.Direction = ""
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			round := aRoundSuggestingALong()
			testCase.shape(&round)

			assert.Equal(t, testCase.expectedOffer, domains.NewTradeJournalLinkDomain(round).Offered())
		})
	}
}

func TestTradeJournalLinkDomainPointsAtTheJournalOfTheBotsMarket(t *testing.T) {
	spotRound := aRoundSuggestingALong()
	spotRound.MarketDataKind = string(market.MarketDataKindKCandle)

	testCases := []struct {
		name        string
		round       strategybot.StrategyBotRoundDto
		expectedUrl string
	}{
		{name: "a contract bot opens the contract journal", round: aRoundSuggestingALong(),
			expectedUrl: "https://app.example.com/contract-trade-journal/new?journalLink=a+b%26c"},
		{name: "a spot bot opens the spot journal", round: spotRound,
			expectedUrl: "https://app.example.com/spot-trade-journal/new?journalLink=a+b%26c"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedUrl,
				domains.NewTradeJournalLinkDomain(testCase.round).UrlFor("https://app.example.com", "a b&c"))
		})
	}
}

func TestStrategyBotMessageEndsWithTheJournalLinkWhenOffered(t *testing.T) {
	round := aRoundSuggestingALong()
	withoutLink := strategybot.NewStrategyBotMessageDomain(round).Text()
	round.JournalLinkUrl = "https://app.example.com/contract-trade-journal/new?journalLink=abc"

	withLink := strategybot.NewStrategyBotMessageDomain(round).Text()

	assert.NotContains(t, withoutLink, "記到交易日誌")
	assert.Equal(t, withoutLink+"\n\n📝 記到交易日誌：https://app.example.com/contract-trade-journal/new?journalLink=abc", withLink)
}
