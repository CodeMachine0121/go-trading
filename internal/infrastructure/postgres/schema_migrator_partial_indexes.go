package postgres

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
)

// AssistantTurnOneRunningPerConversationIndex enforces one running turn per conversation in the database, since a
// check-then-append lets concurrent requests both pass; the write path recognises its violation as a double submit, not
// a fault.
const AssistantTurnOneRunningPerConversationIndex = "idx_assistant_turns_one_running_per_conversation"

// KCandleHistorySyncOneRunningPerSymbolIndex enforces one running history sync per symbol in the database, since a
// check-then-start lets concurrent requests both pass; its violation means a double submit, not a fault.
const KCandleHistorySyncOneRunningPerSymbolIndex = "idx_k_candle_history_sync_runs_one_running_per_symbol"

// ContractKCandleHistorySyncOneRunningPerSymbolIndex is the contract-venue counterpart, separate so a spot sync does
// not block a contract sync of the same name.
const ContractKCandleHistorySyncOneRunningPerSymbolIndex = "idx_k_candle_contract_history_sync_runs_one_running_per_symbol"

// ContractTradeOneOpenPerSymbolDirectionIndex keeps one open trade not deleted per owner, symbol and direction in the
// database, as the venue keeps one position; its violation means a second trade was started instead of adding a fill.
const ContractTradeOneOpenPerSymbolDirectionIndex = "idx_contract_trade_records_one_live_open_per_symbol_direction"

// SpotTradeOneOpenPerSymbolIndex keeps one open spot trade not deleted per owner and symbol; its violation means a
// second trade was started instead of buying more.
const SpotTradeOneOpenPerSymbolIndex = "idx_spot_trade_records_one_live_open_per_symbol"

// SymbolScreeningOneActiveRunPerOwnerIndex keeps each administrator to one queued or running screening, so two
// submissions at once cannot both be admitted.
const SymbolScreeningOneActiveRunPerOwnerIndex = "idx_symbol_screening_runs_one_active_per_owner"

// partialUniqueIndex is a unique index over some of the rows only. Its statement takes the names of the index and of
// the table; the status is inlined from the shared constant because PostgreSQL does not accept parameters in an index
// predicate.
type partialUniqueIndex struct {
	name      string
	table     string
	statement string
}

type partialUniqueIndexList []partialUniqueIndex

var partialUniqueIndexes = partialUniqueIndexList{
	{
		name:  AssistantTurnOneRunningPerConversationIndex,
		table: assistant.AssistantTurn{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (conversation_id) WHERE status = '%s'",
			assistant.AssistantTurnRunning),
	},
	{
		name:  KCandleHistorySyncOneRunningPerSymbolIndex,
		table: kcandle.KCandleHistorySyncRun{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (symbol) WHERE status = '%s'",
			kcandle.KCandleHistorySyncRunning),
	},
	{
		name:  ContractKCandleHistorySyncOneRunningPerSymbolIndex,
		table: contractkcandle.ContractKCandleHistorySyncRun{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (symbol) WHERE status = '%s'",
			kcandle.KCandleHistorySyncRunning),
	},
	{
		name:  ContractTradeOneOpenPerSymbolDirectionIndex,
		table: tradejournal.ContractTradeRecord{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id, symbol, direction) WHERE status = '%s' AND is_deleted = false",
			tradejournal.TradeStatusOpen),
	},
	{
		name:  SpotTradeOneOpenPerSymbolIndex,
		table: tradejournal.SpotTradeRecord{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id, symbol) WHERE status = '%s' AND is_deleted = false",
			tradejournal.TradeStatusOpen),
	},
	{
		name:  SymbolScreeningOneActiveRunPerOwnerIndex,
		table: symbolscreening.SymbolScreeningRun{}.TableName(),
		statement: fmt.Sprintf(
			"CREATE UNIQUE INDEX IF NOT EXISTS ? ON ? (owner_id) WHERE status IN ('%s', '%s')",
			symbolscreening.SymbolScreeningRunQueued, symbolscreening.SymbolScreeningRunRunning),
	},
}

// createIn is idempotent, so running it twice is the same as running it once.
func (p partialUniqueIndexList) createIn(database *gorm.DB) error {
	for _, index := range p {
		created := database.Exec(index.statement, clause.Column{Name: index.name}, clause.Table{Name: index.table})
		if created.Error != nil {
			return fmt.Errorf("create index %s: %w", index.name, created.Error)
		}
	}

	return nil
}
