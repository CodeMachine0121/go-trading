package _interface

import (
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

//go:generate go tool mockgen -source=i_journal_link_offerer.go -destination=mocks/mock_i_journal_link_offerer.go -package=mocks

// IJournalLinkOfferer invites a round's reader to record the trade it suggests.
type IJournalLinkOfferer interface {
	// OfferJournalLink returns the round with its journal link, or unchanged when it suggests nothing to record or no link can be made.
	OfferJournalLink(round strategybot.StrategyBotRoundDto) strategybot.StrategyBotRoundDto
}
