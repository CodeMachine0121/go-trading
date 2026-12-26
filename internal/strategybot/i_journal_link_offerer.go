package strategybot

//go:generate go tool mockgen -source=i_journal_link_offerer.go -destination=i_journal_link_offerer_mock.go -package=strategybot -self_package=github.com/CodeMachine0121/go-trading/internal/strategybot -mock_names=IJournalLinkOfferer=MockJournalLinkOfferer

// IJournalLinkOfferer invites a round's reader to record the trade it suggests.
type IJournalLinkOfferer interface {
	// OfferJournalLink returns the round with its journal link, or unchanged when it suggests nothing to record or no link can be made.
	OfferJournalLink(round StrategyBotRoundDto) StrategyBotRoundDto
}
