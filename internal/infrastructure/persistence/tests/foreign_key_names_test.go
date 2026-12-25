package persistence_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
)

// TestForeignKeyNamesStayTheOnesInTheDatabase repeats part of the schema golden, so that a failure names the key.
// A foreign key under another name is not a rename: the sync adds it beside the one already there.
func TestForeignKeyNamesStayTheOnesInTheDatabase(t *testing.T) {
	database := newGoldenSchemaDatabase(t)
	_, migrateError := persistence.NewSchemaMigrator(database).Migrate()
	require.NoError(t, migrateError)

	foreignKeys := []string{}
	for _, line := range strings.Split(describeSchema(t, database), "\n") {
		constraint, isConstraint := strings.CutPrefix(line, "constraint ")
		name, definition, isForeignKey := strings.Cut(constraint, " | f | ")
		if isConstraint && isForeignKey {
			foreignKeys = append(foreignKeys, name+" | "+definition)
		}
	}

	assert.ElementsMatch(t, []string{
		`AssistantCreatedSubjects.fk_AssistantCreatedSubjects_conversation | FOREIGN KEY (conversation_id) REFERENCES "Conversations"(id) ON DELETE CASCADE`,
		`AssistantPendingRevisions.fk_AssistantTurns_pending_revisions | FOREIGN KEY (assistant_turn_id) REFERENCES "AssistantTurns"(id) ON DELETE CASCADE`,
		`AssistantQueryRecords.fk_AssistantTurns_queries | FOREIGN KEY (assistant_turn_id) REFERENCES "AssistantTurns"(id) ON DELETE CASCADE`,
		`AssistantTurns.fk_Conversations_turns | FOREIGN KEY (conversation_id) REFERENCES "Conversations"(id) ON DELETE CASCADE`,
		`BacktestRunResults.fk_BacktestRuns_result | FOREIGN KEY (backtest_run_id) REFERENCES "BacktestRuns"(id) ON DELETE CASCADE`,
		`BacktestRuns.fk_Users_backtest_runs | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`BinanceTradingKeys.fk_Users_binance_trading_key | FOREIGN KEY (user_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`ChartDrawingBoards.fk_ChartDrawingBoards_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`ConnectorAuthorizationCodes.fk_ConnectorClients_authorization_codes | FOREIGN KEY (connector_client_identifier) REFERENCES "ConnectorClients"(client_identifier) ON DELETE CASCADE`,
		`ConnectorAuthorizationCodes.fk_Users_connector_authorization_codes | FOREIGN KEY (user_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`ConnectorAuthorizationRequests.fk_ConnectorClients_authorization_requests | FOREIGN KEY (connector_client_identifier) REFERENCES "ConnectorClients"(client_identifier) ON DELETE CASCADE`,
		`ContractAutoOrders.fk_StrategyBots_contract_auto_orders | FOREIGN KEY (strategy_bot_id) REFERENCES "StrategyBots"(id) ON DELETE CASCADE`,
		`ContractTradeFills.fk_ContractTradeRecords_fills | FOREIGN KEY (contract_trade_record_id) REFERENCES "ContractTradeRecords"(id) ON DELETE CASCADE`,
		`ContractTradeNotes.fk_ContractTradeRecords_notes | FOREIGN KEY (contract_trade_record_id) REFERENCES "ContractTradeRecords"(id) ON DELETE CASCADE`,
		`ContractTradeRecords.fk_ContractTradeRecords_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`PendingMessages.fk_StrategyBots_pending_messages | FOREIGN KEY (strategy_bot_id) REFERENCES "StrategyBots"(id) ON DELETE CASCADE`,
		`PublishedStrategies.fk_Strategies_publication | FOREIGN KEY (strategy_id) REFERENCES "Strategies"(id) ON DELETE CASCADE`,
		`Sessions.fk_Users_sessions | FOREIGN KEY (user_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`SpotTradeFills.fk_SpotTradeRecords_fills | FOREIGN KEY (spot_trade_record_id) REFERENCES "SpotTradeRecords"(id) ON DELETE CASCADE`,
		`SpotTradeNotes.fk_SpotTradeRecords_notes | FOREIGN KEY (spot_trade_record_id) REFERENCES "SpotTradeRecords"(id) ON DELETE CASCADE`,
		`SpotTradeRecords.fk_SpotTradeRecords_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`Strategies.fk_Strategies_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`StrategyBotRunRecords.fk_StrategyBots_run_records | FOREIGN KEY (strategy_bot_id) REFERENCES "StrategyBots"(id) ON DELETE CASCADE`,
		`StrategyBotWatchedSymbols.fk_StrategyBots_watched_symbols | FOREIGN KEY (strategy_bot_id) REFERENCES "StrategyBots"(id) ON DELETE CASCADE`,
		`StrategyBots.fk_StrategyBots_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`StrategyParameters.fk_Strategies_parameters | FOREIGN KEY (strategy_id) REFERENCES "Strategies"(id) ON DELETE CASCADE`,
		`SymbolScreeningCandidates.fk_SymbolScreeningRuns_candidates | FOREIGN KEY (run_id) REFERENCES "SymbolScreeningRuns"(id) ON DELETE CASCADE`,
		`SymbolScreeningProfiles.fk_SymbolScreeningProfiles_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`SymbolScreeningRuns.fk_SymbolScreeningRuns_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`SymbolScreeningRuns.fk_SymbolScreeningRuns_profile | FOREIGN KEY (profile_id) REFERENCES "SymbolScreeningProfiles"(id) ON DELETE SET NULL`,
		`TelegramDeliveries.fk_Users_telegram_delivery | FOREIGN KEY (user_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`TradeJournalSettings.fk_TradeJournalSettings_user | FOREIGN KEY (user_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`TradeTags.fk_TradeTags_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`TradingStrategies.fk_TradingStrategies_owner | FOREIGN KEY (owner_id) REFERENCES "Users"(id) ON DELETE CASCADE`,
		`TradingStrategyConditionNodes.fk_TradingStrategies_condition_nodes | FOREIGN KEY (trading_strategy_id) REFERENCES "TradingStrategies"(id) ON DELETE CASCADE`,
		`TradingStrategyConditionNodes.fk_TradingStrategyConditionNodes_children | FOREIGN KEY (parent_id) REFERENCES "TradingStrategyConditionNodes"(id) ON DELETE CASCADE`,
		`TradingStrategySignalSourceParameterValues.fk_TradingStrategySignalSources_parameter_values | FOREIGN KEY (trading_strategy_signal_source_id) REFERENCES "TradingStrategySignalSources"(id) ON DELETE CASCADE`,
		`TradingStrategySignalSources.fk_TradingStrategies_signal_sources | FOREIGN KEY (trading_strategy_id) REFERENCES "TradingStrategies"(id) ON DELETE CASCADE`,
		`contract_trade_record_tags.fk_contract_trade_record_tags_contract_trade_record | FOREIGN KEY (contract_trade_record_id) REFERENCES "ContractTradeRecords"(id) ON DELETE CASCADE`,
		`contract_trade_record_tags.fk_contract_trade_record_tags_trade_tag | FOREIGN KEY (trade_tag_id) REFERENCES "TradeTags"(id) ON DELETE CASCADE`,
		`spot_trade_record_tags.fk_spot_trade_record_tags_spot_trade_record | FOREIGN KEY (spot_trade_record_id) REFERENCES "SpotTradeRecords"(id) ON DELETE CASCADE`,
		`spot_trade_record_tags.fk_spot_trade_record_tags_trade_tag | FOREIGN KEY (trade_tag_id) REFERENCES "TradeTags"(id) ON DELETE CASCADE`,
	}, foreignKeys)
}
