package persistence_test

import (
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// persistedEntities are all the entities the migrator syncs; TestEveryMigratedEntityIsCheckedForPins keeps the two alike.
var persistedEntities = []schema.Tabler{
	&kcandle.KCandle{},
	&kcandle.KCandleSummaryDay{},
	&kcandle.KCandleSummary{},
	&tradingsymbol.TradingSymbol{},
	&strategyscript.StrategyScript{},
	&strategyscript.StrategyScriptParameter{},
	&assistant.Conversation{},
	&assistant.AssistantTurn{},
	&assistant.AssistantQueryRecord{},
	&assistant.AssistantPendingRevision{},
	&assistant.AssistantCreatedSubject{},
	&user.User{},
	&user.Session{},
	&connectorauthorization.ConnectorClient{},
	&connectorauthorization.ConnectorAuthorizationRequest{},
	&connectorauthorization.ConnectorAuthorizationCode{},
	&strategyscript.PublishedStrategyScript{},
	&telegramdelivery.TelegramDelivery{},
	&binancetradingkey.BinanceTradingKey{},
	&tradingstrategy.TradingStrategy{},
	&strategybot.StrategyBot{},
	&strategybot.StrategyBotWatchedSymbol{},
	&tradingstrategy.TradingStrategySignalSource{},
	&tradingstrategy.TradingStrategySignalSourceParameterValue{},
	&tradingstrategy.TradingStrategyConditionNode{},
	&strategybot.StrategyBotRunRecord{},
	&kcandle.KCandleHistorySyncRun{},
	&contractkcandle.KCandleContract{},
	&contractkcandle.KCandleContractSummaryDay{},
	&contractkcandle.KCandleContractSummary{},
	&tradingsymbol.ContractTradingSymbol{},
	&contractkcandle.KCandleContractHistorySyncRun{},
	&contractmarketdata.ContractFundingRateSettlement{},
	&contractmarketdata.ContractPositionStatistic{},
	&contractmarketdata.ContractMaintenanceMarginTier{},
	&tradejournal.TradeJournalSetting{},
	&tradejournal.TradeTag{},
	&chartdrawing.ChartDrawingBoard{},
	&tradejournal.ContractTradeRecord{},
	&tradejournal.ContractTradeFill{},
	&tradejournal.ContractTradeNote{},
	&tradejournal.SpotTradeRecord{},
	&tradejournal.SpotTradeFill{},
	&tradejournal.SpotTradeNote{},
	&entities.JobLeadershipLease{},
	&pendingmessage.PendingMessage{},
	&autoorder.ContractAutoOrder{},
	&entities.ReplicaHeartbeat{},
	&livefollow.LiveKCandleSnapshot{},
	&backtest.BacktestRun{},
	&backtest.BacktestRunResult{},
	&symbolscreening.SymbolScreeningProfile{},
	&symbolscreening.SymbolScreeningRun{},
	&symbolscreening.SymbolScreeningCandidate{},
	&symbolscreening.SymbolScreeningKCandle{},
	&symbolscreening.SymbolScreeningFundingRateSettlement{},
}

func parsedEntity(t *testing.T, entity schema.Tabler) *schema.Schema {
	t.Helper()
	// The same naming strategy the connection uses, since persistence configures none of its own.
	entitySchema, parseError := schema.Parse(entity, &sync.Map{}, schema.NamingStrategy{IdentifierMaxLength: 63})
	require.NoError(t, parseError)

	return entitySchema
}

// pinnedName is a name written at the start of a tag setting; options such as priority:1 or OnDelete:CASCADE are not one.
var pinnedName = regexp.MustCompile(`^[A-Za-z0-9_]+(,|$)`)

// Without a pin the database name follows the Go name, so renaming a field would silently add an empty column, a second
// index or a second foreign key. Each failure names the Entity.Field to pin.
func TestEveryColumnIndexAndForeignKeyHasAPinnedName(t *testing.T) {
	for _, entity := range persistedEntities {
		entitySchema := parsedEntity(t, entity)

		for _, field := range entitySchema.Fields {
			fieldName := entitySchema.Name + "." + field.Name
			if field.DBName != "" {
				assert.NotEmpty(t, field.TagSettings["COLUMN"], "%s needs column:%s", fieldName, field.DBName)
			}
			// Read from the raw tag, because one field may take part in several indexes.
			for _, setting := range strings.Split(field.Tag.Get("gorm"), ";") {
				key, name, _ := strings.Cut(setting, ":")
				switch strings.ToUpper(strings.TrimSpace(key)) {
				case "INDEX", "UNIQUEINDEX":
					assert.Regexp(t, pinnedName, name, "%s has an index without a name", fieldName)
				case "UNIQUE":
					assert.Fail(t, "a unique constraint cannot be named in a tag", "%s needs a named uniqueIndex", fieldName)
				}
			}
		}

		for relationName, relation := range entitySchema.Relationships.Relations {
			fieldName := entitySchema.Name + "." + relationName
			settings := relation.Field.TagSettings
			if relation.Type == schema.Many2Many {
				assert.NotEmpty(t, settings["JOINFOREIGNKEY"], "%s needs joinForeignKey", fieldName)
				assert.NotEmpty(t, settings["JOINREFERENCES"], "%s needs joinReferences", fieldName)

				continue
			}
			if settings["CONSTRAINT"] != "-" {
				assert.Regexp(t, pinnedName, settings["CONSTRAINT"], "%s has a foreign key without a name", fieldName)
			}
		}
	}
}

func TestEveryMigratedEntityIsCheckedForPins(t *testing.T) {
	migratedTables, migrateError := persistence.NewSchemaMigrator(newGoldenSchemaDatabase(t)).Migrate()
	require.NoError(t, migrateError)

	checkedTables := make([]string, 0, len(persistedEntities))
	for _, entity := range persistedEntities {
		checkedTables = append(checkedTables, entity.TableName())
	}

	assert.ElementsMatch(t, checkedTables, migratedTables)
}
