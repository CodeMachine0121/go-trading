package tradejournal_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

const (
	bookOwnerID    = uint(7)
	bookStrangerID = uint(8)
	// bookScriptsBefore plus a strategy's identifier is the script it runs.
	bookScriptsBefore = uint(100)
)

var (
	bookNow       = time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	errBookBroken = errors.New("the database went away")
	// writtenFloat is a number outside quotes; money is always written inside them.
	writtenFloat = regexp.MustCompile(`([:\[,])(-?\d+\.\d+(?:e[-+]?\d+)?)`)
)

// tradeBook is the whole feature with everything around it writing down, in order, what it is asked and what it is given.
type tradeBook struct {
	t          *testing.T
	lines      []string
	clockReads int
	// failures are the reads and writes that fail, by name.
	failures map[string]error

	spotTrades     map[uint]tradejournal.SpotTradeRecord
	contractTrades map[uint]tradejournal.ContractTradeRecord
	// tradeCount is the total a page reports, whatever it holds.
	tradeCount        int64
	tags              map[uint]tradejournal.TradeTag
	setting           tradejournal.TradeJournalSetting
	strategies        map[uint]tradingstrategy.TradingStrategy
	spotSymbols       map[string]string
	contracts         map[string]tradingsymbol.ContractTradingSymbol
	latestPrices      map[string]string
	extremes          kcandle.PriceExtremesVo
	settlements       []contractmarketdata.ContractFundingRateSettlement
	tiers             []contractmarketdata.ContractMaintenanceMarginTier
	round             *strategybot.StrategyBotRunRecord
	bot               *strategybot.StrategyBot
	spotCandles       []kcandle.KCandle
	contractCandles   []contractkcandle.ContractKCandle
	scriptSignals     []position.SignalVo
	carriedBySpot     int64
	carriedByContract int64

	engine *gin.Engine
}

func newTradeBook(t *testing.T) *tradeBook {
	specifiedAt, eightHours := bookNow.AddDate(0, 0, -60), 8
	contract := func(symbol string) tradingsymbol.ContractTradingSymbol {
		return tradingsymbol.ContractTradingSymbol{
			Symbol: symbol, TickSize: maybe("0.01"), QuantityStep: maybe("0.001"),
			MinimumQuantity: maybe("0.001"), MinimumNotional: maybe("5"), FundingIntervalHours: &eightHours,
			MaintenanceMarginRate: maybe("0.005"), SpecificationUpdatedAt: &specifiedAt,
		}
	}

	return &tradeBook{
		t: t, failures: map[string]error{},
		spotTrades: map[uint]tradejournal.SpotTradeRecord{}, contractTrades: map[uint]tradejournal.ContractTradeRecord{},
		tags: map[uint]tradejournal.TradeTag{
			1: {ID: 1, OwnerID: bookOwnerID, Kind: "setup", Name: "突破"},
			2: {ID: 2, OwnerID: bookOwnerID, Kind: "setup", Name: "回踩"},
			3: {ID: 3, OwnerID: bookOwnerID, Kind: "mistake", Name: "追價進場"},
			4: {ID: 4, OwnerID: bookOwnerID, Kind: "mistake", Name: "提早出場"},
			5: {ID: 5, OwnerID: bookStrangerID, Kind: "setup", Name: "別人的"},
		},
		setting: tradejournal.TradeJournalSetting{
			ID: 1, UserID: bookOwnerID, MakerFeeRate: maybe("0.02"), TakerFeeRate: maybe("0.05"),
		},
		strategies: map[uint]tradingstrategy.TradingStrategy{
			31: aBookStrategy(31, "現貨黃金交叉", "kCandle"), 32: aBookStrategy(32, "合約黃金交叉", "contractKCandle"),
		},
		spotSymbols:  map[string]string{"BTCUSDT": "crypto", "ETHUSDT": "crypto", "2330": "taiwanStock", "0050": "taiwanStock"},
		contracts:    map[string]tradingsymbol.ContractTradingSymbol{"BTCUSDT": contract("BTCUSDT"), "ETHUSDT": contract("ETHUSDT")},
		latestPrices: map[string]string{"BTCUSDT": "104.5", "ETHUSDT": "3100", "2330": "1105"},
		extremes:     kcandle.PriceExtremesVo{HasPrices: true, LowestPrice: money("93.7"), HighestPrice: money("121.3")},
		tiers: []contractmarketdata.ContractMaintenanceMarginTier{{
			Symbol: "BTCUSDT", Tier: 1, NotionalCap: money("50000"), MaximumLeverage: 100, MaintenanceMarginRate: money("0.004"),
		}},
		tradeCount: 90,
	}
}

func aBookStrategy(id uint, name string, marketDataKind string) tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		ID: id, OwnerID: bookOwnerID, Name: name, MarketDataKind: marketDataKind,
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			ID: 40, TradingStrategyID: id, Label: "A", StrategyScriptID: bookScriptsBefore + id, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 41, TradingStrategyID: id, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 42, TradingStrategyID: id, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}
}

func money(amount string) decimal.Decimal {
	return decimal.RequireFromString(amount)
}

// maybe is no amount at all for a blank.
func maybe(amount string) decimal.NullDecimal {
	if amount == "" {
		return decimal.NullDecimal{}
	}

	return decimal.NewNullDecimal(money(amount))
}

func (t *tradeBook) now() time.Time {
	t.clockReads++

	// Every read is a moment of its own, so a moment read twice instead of once is seen.
	return bookNow.Add(time.Duration(t.clockReads) * time.Millisecond)
}

// step writes down what was asked and gives the failure this step has, if any.
func (t *tradeBook) step(name string, format string, values ...any) error {
	t.lines = append(t.lines, strings.TrimSpace(name+" "+fmt.Sprintf(format, values...)))

	return t.failures[name]
}

// written is a value as JSON without its empty fields, so a line shows what is there.
func written(value any) string {
	encoded, encodeError := json.Marshal(value)
	if encodeError != nil {
		return encodeError.Error()
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	opened := any(nil)
	if decodeError := decoder.Decode(&opened); decodeError != nil {
		return decodeError.Error()
	}
	shortened, _ := withoutBlanks(opened)
	line, encodeAgainError := json.Marshal(shortened)
	if encodeAgainError != nil {
		return encodeAgainError.Error()
	}

	return string(line)
}

func withoutBlanks(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		for key, field := range typed {
			shortened, isFilled := withoutBlanks(field)
			if !isFilled {
				delete(typed, key)

				continue
			}
			typed[key] = shortened
		}

		return typed, len(typed) > 0
	case []any:
		for index, element := range typed {
			typed[index], _ = withoutBlanks(element)
		}

		return typed, len(typed) > 0
	case json.Number:
		return typed, typed.String() != "0"
	case string:
		return typed, typed != "" && typed != "0" && typed != "0001-01-01T00:00:00Z"
	case bool:
		return typed, typed
	default:
		return typed, typed != nil
	}
}

// inOrder lists a book's trades by identifier.
func inOrder[Trade any](trades map[uint]Trade, keeps func(trade Trade) bool) []Trade {
	kept := []Trade{}
	for id := range uint(1000) {
		if trade, isHeld := trades[id]; isHeld && keeps(trade) {
			kept = append(kept, trade)
		}
	}

	return kept
}

func (t *tradeBook) spotRecords() *tradejournal.MockSpotTradeRecordRepository {
	repository := tradejournal.NewMockSpotTradeRecordRepository(t.t)
	calls := repository.EXPECT()
	keep := func(record tradejournal.SpotTradeRecord) tradejournal.SpotTradeRecord {
		record.Fills, record.Notes = slices.Clone(record.Fills), slices.Clone(record.Notes)
		for index := range record.Fills {
			if record.Fills[index].ID == 0 {
				record.Fills[index].ID = record.ID*10 + uint(index) + 1
			}
		}
		for index := range record.Notes {
			record.Notes[index].ID = uint(index) + 1
		}
		t.spotTrades[record.ID] = record

		return record
	}
	calls.Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record tradejournal.SpotTradeRecord) (tradejournal.SpotTradeRecord, error) {
			if failure := t.step("create spot trade", "%s", written(record)); failure != nil {
				return tradejournal.SpotTradeRecord{}, failure
			}
			record.ID = 50

			return keep(record), nil
		}).Maybe()
	calls.Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record tradejournal.SpotTradeRecord) (tradejournal.SpotTradeRecord, error) {
			if failure := t.step("save spot trade", "%s", written(record)); failure != nil {
				return tradejournal.SpotTradeRecord{}, failure
			}

			return keep(record), nil
		}).Maybe()
	calls.FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (tradejournal.SpotTradeRecord, error) {
			failure := t.step("read spot trade", "%d", id)
			record, isKept := t.spotTrades[id]
			if failure == nil && !isKept {
				failure = tradejournal.SpotTradeNotFound(id)
			}

			return record, failure
		}).Maybe()
	calls.ListPageByOwner(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, filter tradejournal.TradeListFilterVo) ([]tradejournal.SpotTradeRecord, int64, error) {
			failure := t.step("read a page of spot trades", "of %d, %s", ownerID, written(filter))

			return inOrder(t.spotTrades, func(tradejournal.SpotTradeRecord) bool { return true }), t.tradeCount, failure
		}).Maybe()
	closed := func(record tradejournal.SpotTradeRecord) bool { return record.ClosedAt != nil }
	calls.ListClosedByOwner(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, closedSince *time.Time) ([]tradejournal.SpotTradeRecord, error) {
			return inOrder(t.spotTrades, closed), t.step("read closed spot trades", "of %d since %s", ownerID, written(closedSince))
		}).Maybe()
	calls.ListClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, strategyID uint) ([]tradejournal.SpotTradeRecord, error) {
			return inOrder(t.spotTrades, closed), t.step("read closed spot trades following", "of %d, strategy %d", ownerID, strategyID)
		}).Maybe()
	calls.FindOpenByOwnerSymbol(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, symbol string) (tradejournal.SpotTradeRecord, bool, error) {
			failure := t.step("read open spot trade", "of %d on %s", ownerID, symbol)
			open := inOrder(t.spotTrades, func(record tradejournal.SpotTradeRecord) bool {
				return record.ClosedAt == nil && record.Symbol == symbol
			})
			if failure != nil || len(open) == 0 {
				return tradejournal.SpotTradeRecord{}, false, failure
			}

			return open[0], true, nil
		}).Maybe()
	calls.MarkDeleted(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint, deletedAt time.Time) error {
			return t.step("delete spot trade", "%d at %s", id, written(deletedAt))
		}).Maybe()
	calls.CountByTag(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, tagID uint) (int64, error) {
		return t.carriedBySpot, t.step("count spot trades with tag", "%d", tagID)
	}).Maybe()

	return repository
}

func (t *tradeBook) contractRecords() *tradejournal.MockContractTradeRecordRepository {
	repository := tradejournal.NewMockContractTradeRecordRepository(t.t)
	calls := repository.EXPECT()
	keep := func(record tradejournal.ContractTradeRecord) tradejournal.ContractTradeRecord {
		record.Fills, record.Notes = slices.Clone(record.Fills), slices.Clone(record.Notes)
		for index := range record.Fills {
			if record.Fills[index].ID == 0 {
				record.Fills[index].ID = record.ID*10 + uint(index) + 1
			}
		}
		for index := range record.Notes {
			record.Notes[index].ID = uint(index) + 1
		}
		t.contractTrades[record.ID] = record

		return record
	}
	calls.Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
			if failure := t.step("create contract trade", "%s", written(record)); failure != nil {
				return tradejournal.ContractTradeRecord{}, failure
			}
			record.ID = 50

			return keep(record), nil
		}).Maybe()
	calls.Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
			if failure := t.step("save contract trade", "%s", written(record)); failure != nil {
				return tradejournal.ContractTradeRecord{}, failure
			}

			return keep(record), nil
		}).Maybe()
	calls.FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (tradejournal.ContractTradeRecord, error) {
			failure := t.step("read contract trade", "%d", id)
			record, isKept := t.contractTrades[id]
			if failure == nil && !isKept {
				failure = tradejournal.ContractTradeNotFound(id)
			}

			return record, failure
		}).Maybe()
	calls.ListPageByOwner(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, filter tradejournal.TradeListFilterVo) ([]tradejournal.ContractTradeRecord, int64, error) {
			failure := t.step("read a page of contract trades", "of %d, %s", ownerID, written(filter))

			return inOrder(t.contractTrades, func(tradejournal.ContractTradeRecord) bool { return true }), t.tradeCount, failure
		}).Maybe()
	closed := func(record tradejournal.ContractTradeRecord) bool { return record.ClosedAt != nil }
	calls.ListClosedByOwner(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, closedSince *time.Time) ([]tradejournal.ContractTradeRecord, error) {
			return inOrder(t.contractTrades, closed),
				t.step("read closed contract trades", "of %d since %s", ownerID, written(closedSince))
		}).Maybe()
	calls.ListClosedByOwnerAndTradingStrategy(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, strategyID uint) ([]tradejournal.ContractTradeRecord, error) {
			return inOrder(t.contractTrades, closed),
				t.step("read closed contract trades following", "of %d, strategy %d", ownerID, strategyID)
		}).Maybe()
	calls.FindOpenByOwnerSymbolDirection(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, symbol string, direction string) (tradejournal.ContractTradeRecord, bool, error) {
			failure := t.step("read open contract trade", "of %d on %s, %s", ownerID, symbol, direction)
			open := inOrder(t.contractTrades, func(record tradejournal.ContractTradeRecord) bool {
				return record.ClosedAt == nil && record.Symbol == symbol && record.Direction == direction
			})
			if failure != nil || len(open) == 0 {
				return tradejournal.ContractTradeRecord{}, false, failure
			}

			return open[0], true, nil
		}).Maybe()
	calls.MarkDeleted(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint, deletedAt time.Time) error {
			return t.step("delete contract trade", "%d at %s", id, written(deletedAt))
		}).Maybe()
	calls.CountByTag(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, tagID uint) (int64, error) {
		return t.carriedByContract, t.step("count contract trades with tag", "%d", tagID)
	}).Maybe()

	return repository
}

func (t *tradeBook) tradeTags() *tradejournal.MockTradeTagRepository {
	repository := tradejournal.NewMockTradeTagRepository(t.t)
	calls := repository.EXPECT()
	calls.ListByIDs(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, ids []uint) ([]tradejournal.TradeTag, error) {
		found := inOrder(t.tags, func(tag tradejournal.TradeTag) bool { return slices.Contains(ids, tag.ID) })

		return found, t.step("read tags", "%v", ids)
	}).Maybe()
	calls.ListByOwner(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, ownerID uint) ([]tradejournal.TradeTag, error) {
		return inOrder(t.tags, func(tag tradejournal.TradeTag) bool { return tag.OwnerID == ownerID }),
			t.step("list tags", "of %d", ownerID)
	}).Maybe()
	calls.FindByID(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, id uint) (tradejournal.TradeTag, error) {
		failure := t.step("read tag", "%d", id)
		tag, isKept := t.tags[id]
		if failure == nil && !isKept {
			failure = tradejournal.TradeTagNotFound(id)
		}

		return tag, failure
	}).Maybe()
	calls.Create(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, tag tradejournal.TradeTag) (tradejournal.TradeTag, error) {
		failure := t.step("create tag", "%s", written(tag))
		tag.ID = 60

		return tag, failure
	}).Maybe()
	calls.CreateIfAbsent(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, tags []tradejournal.TradeTag) error {
		return t.step("create tags if absent", "%s", written(tags))
	}).Maybe()
	calls.Rename(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint, name string) (tradejournal.TradeTag, error) {
			tag := t.tags[id]
			tag.Name = name

			return tag, t.step("rename tag", "%d to %s", id, name)
		}).Maybe()
	calls.Delete(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, id uint) error {
		return t.step("delete tag", "%d", id)
	}).Maybe()

	return repository
}

func (t *tradeBook) settings() *tradejournal.MockTradeJournalSettingRepository {
	repository := tradejournal.NewMockTradeJournalSettingRepository(t.t)
	calls := repository.EXPECT()
	calls.FindByUser(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, userID uint) (tradejournal.TradeJournalSetting, bool, error) {
			return t.setting, true, t.step("read journal setting", "of %d", userID)
		}).Maybe()
	calls.SaveFeeRates(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, setting tradejournal.TradeJournalSetting) (tradejournal.TradeJournalSetting, error) {
			return setting, t.step("save fee rates", "%s", written(setting))
		}).Maybe()
	calls.MarkDefaultMistakeTagsSeeded(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, userID uint, seededAt time.Time) error {
			return t.step("mark default tags handed out", "to %d at %s", userID, written(seededAt))
		}).Maybe()

	return repository
}

func (t *tradeBook) strategyBook() *tradingstrategy.MockTradingStrategyRepository {
	repository := tradingstrategy.NewMockTradingStrategyRepository(t.t)
	calls := repository.EXPECT()
	calls.ListSummariesByOwnerAndIDs(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint, ids []uint) ([]tradingstrategy.TradingStrategy, error) {
			failure := t.step("read strategy names", "of %d, %v", ownerID, ids)
			if failure != nil {
				return nil, failure
			}

			return inOrder(t.strategies, func(strategy tradingstrategy.TradingStrategy) bool {
				return slices.Contains(ids, strategy.ID)
			}), nil
		}).Maybe()
	calls.FindByID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (tradingstrategy.TradingStrategy, error) {
			failure := t.step("read strategy", "%d", id)
			strategy, isKept := t.strategies[id]
			if failure == nil && !isKept {
				failure = tradingstrategy.TradingStrategyNotFound(id)
			}

			return strategy, failure
		}).Maybe()

	return repository
}

func (t *tradeBook) spotMarket(deps *tradejournal.Deps) {
	tradingSymbols := tradingsymbol.NewMockTradingSymbolRepository(t.t)
	tradingSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			failure := t.step("read spot symbol", "%s", symbol)
			storedMarket, isRegistered := t.spotSymbols[symbol]

			return tradingsymbol.TradingSymbol{Symbol: symbol, Market: storedMarket}, isRegistered, failure
		}).Maybe()
	kCandles := kcandle.NewMockKCandleRepository(t.t)
	kCandles.EXPECT().ListLatestBySymbols(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbols []string) ([]kcandle.KCandle, error) {
			failure := t.step("read latest spot prices", "of %v", symbols)
			candles := []kcandle.KCandle{}
			for _, symbol := range symbols {
				if price, isKnown := t.latestPrices[symbol]; isKnown {
					candles = append(candles, kcandle.KCandle{Symbol: symbol, Close: money(price)})
				}
			}

			return candles, failure
		}).Maybe()
	kCandles.EXPECT().FindPriceExtremesInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string, startTime time.Time, endTime time.Time) (kcandle.PriceExtremesVo, error) {
			return t.extremes, t.step("read spot extremes", "of %s from %s to %s", symbol, written(startTime), written(endTime))
		}).Maybe()
	kCandles.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			failure := t.step("read spot candles", "of %s from %s to %s, at most %d",
				query.Symbol(), written(query.StartTime()), written(query.EndTime()), limit)

			return t.spotCandles, failure
		}).Maybe()
	kCandles.EXPECT().ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	scripts := indicator.NewMockIndicatorScriptProxy(t.t)
	scripts.EXPECT().ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain, candles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return t.signalsSaid(), t.step("run spot script", "%q over %d candles", script, len(candles))
		}).Maybe()

	deps.TradingSymbols, deps.KCandles = tradingSymbols, kCandles
	deps.Backtests = backtest.NewBacktestUseCase(
		kCandles, scripts, t.now, tradingSymbols, testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
}

func (t *tradeBook) signalsSaid() []map[string]indicator.IndicatorValueVo {
	said := []map[string]indicator.IndicatorValueVo{}
	for _, signal := range t.scriptSignals {
		said = append(said, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return said
}

func (t *tradeBook) contractMarket(deps *tradejournal.Deps) {
	contractSymbols := tradingsymbol.NewMockContractTradingSymbolRepository(t.t)
	contractSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			failure := t.step("read contract", "%s", symbol)
			contract, isRegistered := t.contracts[symbol]

			return contract, isRegistered, failure
		}).Maybe()
	contractSymbols.EXPECT().ListBySymbols(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error) {
			failure := t.step("read contracts", "%v", symbols)
			found := []tradingsymbol.ContractTradingSymbol{}
			for _, symbol := range symbols {
				if contract, isRegistered := t.contracts[symbol]; isRegistered {
					found = append(found, contract)
				}
			}

			return found, failure
		}).Maybe()
	kCandles := contractkcandle.NewMockContractKCandleRepository(t.t)
	kCandles.EXPECT().ListLatestBySymbols(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbols []string) ([]contractkcandle.ContractKCandle, error) {
			failure := t.step("read latest contract prices", "of %v", symbols)
			candles := []contractkcandle.ContractKCandle{}
			for _, symbol := range symbols {
				if price, isKnown := t.latestPrices[symbol]; isKnown {
					candles = append(candles, contractkcandle.ContractKCandle{Symbol: symbol, Close: money(price)})
				}
			}

			return candles, failure
		}).Maybe()
	kCandles.EXPECT().FindPriceExtremesInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string, startTime time.Time, endTime time.Time) (kcandle.PriceExtremesVo, error) {
			return t.extremes,
				t.step("read contract extremes", "of %s from %s to %s", symbol, written(startTime), written(endTime))
		}).Maybe()
	kCandles.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.ContractKCandle, error) {
			failure := t.step("read contract candles", "of %s from %s to %s, at most %d",
				query.Symbol(), written(query.StartTime()), written(query.EndTime()), limit)

			return t.contractCandles, failure
		}).Maybe()
	kCandles.EXPECT().ListLatestBefore(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	settlements := contractmarketdata.NewMockContractFundingRateSettlementRepository(t.t)
	settlements.EXPECT().ListInSymbolWindows(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, windows []kcandle.SymbolTimeWindowVo) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			return t.settlements, t.step("read settlements", "in %s", written(windows))
		}).Maybe()
	settlements.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	settlements.EXPECT().FindLatestBefore(mock.Anything, mock.Anything, mock.Anything).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).Maybe()
	tiers := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(t.t)
	tiers.EXPECT().ListBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) ([]contractmarketdata.ContractMaintenanceMarginTier, error) {
			return t.tiers, t.step("read margin tiers", "of %s", symbol)
		}).Maybe()
	statistics := contractmarketdata.NewMockContractPositionStatisticRepository(t.t)
	statistics.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	statistics.EXPECT().ListStatisticTimesInRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	statistics.EXPECT().ListAtTimes(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	scripts := indicator.NewMockContractIndicatorScriptProxy(t.t)
	scripts.EXPECT().ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain, candles []contractkcandle.ContractKCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return t.signalsSaid(), t.step("run contract script", "%q over %d candles", script, len(candles))
		}).Maybe()

	deps.ContractTradingSymbols, deps.ContractKCandles = contractSymbols, kCandles
	deps.ContractMaintenanceMarginTiers, deps.ContractFundingRateSettlements = tiers, settlements
	deps.ContractBacktests = backtest.NewContractBacktestUseCase(
		kCandles, settlements, statistics, contractSymbols, tiers, scripts,
		contractorderflowtest.NoOrderFlow(t.t), t.now, 1000, 0)
}

func (t *tradeBook) journalLinks() *tradejournal.TradeJournalLinkUseCase {
	runRecords := strategybot.NewMockStrategyBotRunRecordRepository(t.t)
	runRecords.EXPECT().FindByJournalLinkIdentifier(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, identifier string) (strategybot.StrategyBotRunRecord, bool, error) {
			failure := t.step("read round of link", "%s", identifier)
			if t.round == nil {
				return strategybot.StrategyBotRunRecord{}, false, failure
			}

			return *t.round, true, failure
		}).Maybe()
	bots := strategybot.NewMockStrategyBotRepository(t.t)
	bots.EXPECT().FindByID(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, id uint) (strategybot.StrategyBot, error) {
		failure := t.step("read bot", "%d", id)
		if failure != nil {
			return strategybot.StrategyBot{}, failure
		}
		if t.bot == nil {
			return strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(id)
		}

		return *t.bot, nil
	}).Maybe()

	return tradejournal.NewTradeJournalLinkUseCase(user.NewMockOpaqueIdentifierProxy(t.t), runRecords, bots, "https://console.example")
}

// opens builds the feature around what the book holds and registers its routes.
func (t *tradeBook) opens() {
	scripts := strategyscript.NewMockStrategyScriptRepository(t.t)
	scripts.EXPECT().FindByID(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
		return strategyscript.StrategyScript{
			ID: id, OwnerID: bookOwnerID, Script: "the script", ResultType: "signal",
			MarketDataKind: t.strategies[id-bookScriptsBefore].MarketDataKind,
		}, t.step("read script", "%d", id)
	}).Maybe()
	published := strategyscript.NewMockPublishedStrategyScriptRepository(t.t)
	published.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()
	strategies := t.strategyBook()

	deps := tradejournal.Deps{
		ContractTradeRecords: t.contractRecords(), SpotTradeRecords: t.spotRecords(),
		TradeTags: t.tradeTags(), Settings: t.settings(), JournalLinks: t.journalLinks(),
		TradingStrategies: strategies, Strategies: tradingstrategy.NewTradingStrategyUseCase(strategies, nil, nil),
		SignalSources: backtest.NewBacktestSignalSourceUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(scripts, published)),
		BacktestTimeAllowance: time.Minute, Now: t.now, RequiresSignIn: testsupport.DoorOpenFor(t.t, bookOwnerID),
	}
	t.spotMarket(&deps)
	t.contractMarket(&deps)

	gin.SetMode(gin.TestMode)
	t.engine = gin.New()
	tradejournal.Register(t.engine, deps)
}

// send sends one request as the owner; the answer keeps its field order, and floats only the digits every machine agrees on.
func (t *tradeBook) send(method string, path string, body string) {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	t.engine.ServeHTTP(recorder, request)

	answer := writtenFloat.ReplaceAllStringFunc(recorder.Body.String(), func(found string) string {
		figure, parseError := strconv.ParseFloat(found[1:], 64)
		if parseError != nil {
			return found
		}

		return found[:1] + strconv.FormatFloat(figure, 'g', 10, 64)
	})
	t.lines = append(t.lines, fmt.Sprintf("%s %s answers %d %s", method, path, recorder.Code, answer))
}
