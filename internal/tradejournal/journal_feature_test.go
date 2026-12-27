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
	"go.uber.org/mock/gomock"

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
	contractCandles   []contractkcandle.KCandleContract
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
		extremes:     kcandle.PriceExtremesVo{Has: true, LowestPrice: money("93.7"), HighestPrice: money("121.3")},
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

func (book *tradeBook) now() time.Time {
	book.clockReads++

	// Every read is a moment of its own, so a moment read twice instead of once is seen.
	return bookNow.Add(time.Duration(book.clockReads) * time.Millisecond)
}

// step writes down what was asked and gives the failure this step has, if any.
func (book *tradeBook) step(name string, format string, values ...any) error {
	book.lines = append(book.lines, strings.TrimSpace(name+" "+fmt.Sprintf(format, values...)))

	return book.failures[name]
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

func (book *tradeBook) spotRecords(controller *gomock.Controller) *tradejournal.MockSpotTradeRecordRepository {
	repository := tradejournal.NewMockSpotTradeRecordRepository(controller)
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
		book.spotTrades[record.ID] = record

		return record
	}
	calls.Create(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, record tradejournal.SpotTradeRecord) (tradejournal.SpotTradeRecord, error) {
			if failure := book.step("create spot trade", "%s", written(record)); failure != nil {
				return tradejournal.SpotTradeRecord{}, failure
			}
			record.ID = 50

			return keep(record), nil
		}).AnyTimes()
	calls.Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, record tradejournal.SpotTradeRecord) (tradejournal.SpotTradeRecord, error) {
			if failure := book.step("save spot trade", "%s", written(record)); failure != nil {
				return tradejournal.SpotTradeRecord{}, failure
			}

			return keep(record), nil
		}).AnyTimes()
	calls.FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (tradejournal.SpotTradeRecord, error) {
			failure := book.step("read spot trade", "%d", id)
			record, isKept := book.spotTrades[id]
			if failure == nil && !isKept {
				failure = tradejournal.SpotTradeNotFound(id)
			}

			return record, failure
		}).AnyTimes()
	calls.FindPageByOwner(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, filter tradejournal.TradeListFilterVo) ([]tradejournal.SpotTradeRecord, int64, error) {
			failure := book.step("read a page of spot trades", "of %d, %s", ownerID, written(filter))

			return inOrder(book.spotTrades, func(tradejournal.SpotTradeRecord) bool { return true }), book.tradeCount, failure
		}).AnyTimes()
	closed := func(record tradejournal.SpotTradeRecord) bool { return record.ClosedAt != nil }
	calls.FindClosedByOwner(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, closedSince *time.Time) ([]tradejournal.SpotTradeRecord, error) {
			return inOrder(book.spotTrades, closed), book.step("read closed spot trades", "of %d since %s", ownerID, written(closedSince))
		}).AnyTimes()
	calls.FindClosedByOwnerAndTradingStrategy(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, strategyID uint) ([]tradejournal.SpotTradeRecord, error) {
			return inOrder(book.spotTrades, closed), book.step("read closed spot trades following", "of %d, strategy %d", ownerID, strategyID)
		}).AnyTimes()
	calls.FindOpenByOwnerSymbol(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, symbol string) (tradejournal.SpotTradeRecord, bool, error) {
			failure := book.step("read open spot trade", "of %d on %s", ownerID, symbol)
			open := inOrder(book.spotTrades, func(record tradejournal.SpotTradeRecord) bool {
				return record.ClosedAt == nil && record.Symbol == symbol
			})
			if failure != nil || len(open) == 0 {
				return tradejournal.SpotTradeRecord{}, false, failure
			}

			return open[0], true, nil
		}).AnyTimes()
	calls.MarkDeleted(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint, deletedAt time.Time) error {
			return book.step("delete spot trade", "%d at %s", id, written(deletedAt))
		}).AnyTimes()
	calls.CountByTag(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, tagID uint) (int64, error) {
		return book.carriedBySpot, book.step("count spot trades with tag", "%d", tagID)
	}).AnyTimes()

	return repository
}

func (book *tradeBook) contractRecords(controller *gomock.Controller) *tradejournal.MockContractTradeRecordRepository {
	repository := tradejournal.NewMockContractTradeRecordRepository(controller)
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
		book.contractTrades[record.ID] = record

		return record
	}
	calls.Create(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
			if failure := book.step("create contract trade", "%s", written(record)); failure != nil {
				return tradejournal.ContractTradeRecord{}, failure
			}
			record.ID = 50

			return keep(record), nil
		}).AnyTimes()
	calls.Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
			if failure := book.step("save contract trade", "%s", written(record)); failure != nil {
				return tradejournal.ContractTradeRecord{}, failure
			}

			return keep(record), nil
		}).AnyTimes()
	calls.FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (tradejournal.ContractTradeRecord, error) {
			failure := book.step("read contract trade", "%d", id)
			record, isKept := book.contractTrades[id]
			if failure == nil && !isKept {
				failure = tradejournal.ContractTradeNotFound(id)
			}

			return record, failure
		}).AnyTimes()
	calls.FindPageByOwner(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, filter tradejournal.TradeListFilterVo) ([]tradejournal.ContractTradeRecord, int64, error) {
			failure := book.step("read a page of contract trades", "of %d, %s", ownerID, written(filter))

			return inOrder(book.contractTrades, func(tradejournal.ContractTradeRecord) bool { return true }), book.tradeCount, failure
		}).AnyTimes()
	closed := func(record tradejournal.ContractTradeRecord) bool { return record.ClosedAt != nil }
	calls.FindClosedByOwner(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, closedSince *time.Time) ([]tradejournal.ContractTradeRecord, error) {
			return inOrder(book.contractTrades, closed),
				book.step("read closed contract trades", "of %d since %s", ownerID, written(closedSince))
		}).AnyTimes()
	calls.FindClosedByOwnerAndTradingStrategy(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, strategyID uint) ([]tradejournal.ContractTradeRecord, error) {
			return inOrder(book.contractTrades, closed),
				book.step("read closed contract trades following", "of %d, strategy %d", ownerID, strategyID)
		}).AnyTimes()
	calls.FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, symbol string, direction string) (tradejournal.ContractTradeRecord, bool, error) {
			failure := book.step("read open contract trade", "of %d on %s, %s", ownerID, symbol, direction)
			open := inOrder(book.contractTrades, func(record tradejournal.ContractTradeRecord) bool {
				return record.ClosedAt == nil && record.Symbol == symbol && record.Direction == direction
			})
			if failure != nil || len(open) == 0 {
				return tradejournal.ContractTradeRecord{}, false, failure
			}

			return open[0], true, nil
		}).AnyTimes()
	calls.MarkDeleted(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint, deletedAt time.Time) error {
			return book.step("delete contract trade", "%d at %s", id, written(deletedAt))
		}).AnyTimes()
	calls.CountByTag(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, tagID uint) (int64, error) {
		return book.carriedByContract, book.step("count contract trades with tag", "%d", tagID)
	}).AnyTimes()

	return repository
}

func (book *tradeBook) tradeTags(controller *gomock.Controller) *tradejournal.MockTradeTagRepository {
	repository := tradejournal.NewMockTradeTagRepository(controller)
	calls := repository.EXPECT()
	calls.FindByIDs(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, ids []uint) ([]tradejournal.TradeTag, error) {
		found := inOrder(book.tags, func(tag tradejournal.TradeTag) bool { return slices.Contains(ids, tag.ID) })

		return found, book.step("read tags", "%v", ids)
	}).AnyTimes()
	calls.FindAllByOwner(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, ownerID uint) ([]tradejournal.TradeTag, error) {
		return inOrder(book.tags, func(tag tradejournal.TradeTag) bool { return tag.OwnerID == ownerID }),
			book.step("list tags", "of %d", ownerID)
	}).AnyTimes()
	calls.FindOne(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, id uint) (tradejournal.TradeTag, error) {
		failure := book.step("read tag", "%d", id)
		tag, isKept := book.tags[id]
		if failure == nil && !isKept {
			failure = tradejournal.TradeTagNotFound(id)
		}

		return tag, failure
	}).AnyTimes()
	calls.Create(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, tag tradejournal.TradeTag) (tradejournal.TradeTag, error) {
		failure := book.step("create tag", "%s", written(tag))
		tag.ID = 60

		return tag, failure
	}).AnyTimes()
	calls.CreateIfAbsent(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, tags []tradejournal.TradeTag) error {
		return book.step("create tags if absent", "%s", written(tags))
	}).AnyTimes()
	calls.Rename(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint, name string) (tradejournal.TradeTag, error) {
			tag := book.tags[id]
			tag.Name = name

			return tag, book.step("rename tag", "%d to %s", id, name)
		}).AnyTimes()
	calls.Delete(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, id uint) error {
		return book.step("delete tag", "%d", id)
	}).AnyTimes()

	return repository
}

func (book *tradeBook) settings(controller *gomock.Controller) *tradejournal.MockTradeJournalSettingRepository {
	repository := tradejournal.NewMockTradeJournalSettingRepository(controller)
	calls := repository.EXPECT()
	calls.FindOneByUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, userID uint) (tradejournal.TradeJournalSetting, bool, error) {
			return book.setting, true, book.step("read journal setting", "of %d", userID)
		}).AnyTimes()
	calls.SaveFeeRates(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, setting tradejournal.TradeJournalSetting) (tradejournal.TradeJournalSetting, error) {
			return setting, book.step("save fee rates", "%s", written(setting))
		}).AnyTimes()
	calls.MarkDefaultMistakeTagsSeeded(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, userID uint, seededAt time.Time) error {
			return book.step("mark default tags handed out", "to %d at %s", userID, written(seededAt))
		}).AnyTimes()

	return repository
}

func (book *tradeBook) strategyBook(controller *gomock.Controller) *tradingstrategy.MockTradingStrategyRepository {
	repository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	calls := repository.EXPECT()
	calls.FindSummariesByOwnerAndIDs(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, ownerID uint, ids []uint) ([]tradingstrategy.TradingStrategy, error) {
			failure := book.step("read strategy names", "of %d, %v", ownerID, ids)
			if failure != nil {
				return nil, failure
			}

			return inOrder(book.strategies, func(strategy tradingstrategy.TradingStrategy) bool {
				return slices.Contains(ids, strategy.ID)
			}), nil
		}).AnyTimes()
	calls.FindOne(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id uint) (tradingstrategy.TradingStrategy, error) {
			failure := book.step("read strategy", "%d", id)
			strategy, isKept := book.strategies[id]
			if failure == nil && !isKept {
				failure = tradingstrategy.TradingStrategyNotFound(id)
			}

			return strategy, failure
		}).AnyTimes()

	return repository
}

func (book *tradeBook) spotMarket(controller *gomock.Controller, deps *tradejournal.Deps) {
	tradingSymbols := tradingsymbol.NewMockTradingSymbolRepository(controller)
	tradingSymbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			failure := book.step("read spot symbol", "%s", symbol)
			storedMarket, isRegistered := book.spotSymbols[symbol]

			return tradingsymbol.TradingSymbol{Symbol: symbol, Market: storedMarket}, isRegistered, failure
		}).AnyTimes()
	kCandles := kcandle.NewMockKCandleRepository(controller)
	kCandles.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbols []string) ([]kcandle.KCandle, error) {
			failure := book.step("read latest spot prices", "of %v", symbols)
			candles := []kcandle.KCandle{}
			for _, symbol := range symbols {
				if price, isKnown := book.latestPrices[symbol]; isKnown {
					candles = append(candles, kcandle.KCandle{Symbol: symbol, Close: money(price)})
				}
			}

			return candles, failure
		}).AnyTimes()
	kCandles.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string, startTime time.Time, endTime time.Time) (kcandle.PriceExtremesVo, error) {
			return book.extremes, book.step("read spot extremes", "of %s from %s to %s", symbol, written(startTime), written(endTime))
		}).AnyTimes()
	kCandles.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			failure := book.step("read spot candles", "of %s from %s to %s, at most %d",
				query.Symbol(), written(query.StartTime()), written(query.EndTime()), limit)

			return book.spotCandles, failure
		}).AnyTimes()
	kCandles.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	scripts := indicator.NewMockIndicatorScriptProxy(controller)
	scripts.EXPECT().ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain, candles []kcandle.KCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return book.signalsSaid(), book.step("run spot script", "%q over %d candles", script, len(candles))
		}).AnyTimes()

	deps.TradingSymbols, deps.KCandles = tradingSymbols, kCandles
	deps.Backtests = backtest.NewBacktestUseCase(
		kCandles, scripts, book.now, tradingSymbols, testsupport.CryptoOnlyMarketCatalog(), 1000, 0)
}

func (book *tradeBook) signalsSaid() []map[string]indicator.IndicatorValueVo {
	said := []map[string]indicator.IndicatorValueVo{}
	for _, signal := range book.scriptSignals {
		said = append(said, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
	}

	return said
}

func (book *tradeBook) contractMarket(controller *gomock.Controller, deps *tradejournal.Deps) {
	contractSymbols := tradingsymbol.NewMockContractTradingSymbolRepository(controller)
	contractSymbols.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			failure := book.step("read contract", "%s", symbol)
			contract, isRegistered := book.contracts[symbol]

			return contract, isRegistered, failure
		}).AnyTimes()
	contractSymbols.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error) {
			failure := book.step("read contracts", "%v", symbols)
			found := []tradingsymbol.ContractTradingSymbol{}
			for _, symbol := range symbols {
				if contract, isRegistered := book.contracts[symbol]; isRegistered {
					found = append(found, contract)
				}
			}

			return found, failure
		}).AnyTimes()
	kCandles := contractkcandle.NewMockKCandleContractRepository(controller)
	kCandles.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbols []string) ([]contractkcandle.KCandleContract, error) {
			failure := book.step("read latest contract prices", "of %v", symbols)
			candles := []contractkcandle.KCandleContract{}
			for _, symbol := range symbols {
				if price, isKnown := book.latestPrices[symbol]; isKnown {
					candles = append(candles, contractkcandle.KCandleContract{Symbol: symbol, Close: money(price)})
				}
			}

			return candles, failure
		}).AnyTimes()
	kCandles.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string, startTime time.Time, endTime time.Time) (kcandle.PriceExtremesVo, error) {
			return book.extremes,
				book.step("read contract extremes", "of %s from %s to %s", symbol, written(startTime), written(endTime))
		}).AnyTimes()
	kCandles.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.KCandleContract, error) {
			failure := book.step("read contract candles", "of %s from %s to %s, at most %d",
				query.Symbol(), written(query.StartTime()), written(query.EndTime()), limit)

			return book.contractCandles, failure
		}).AnyTimes()
	kCandles.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	settlements := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	settlements.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, windows []kcandle.SymbolTimeWindowVo) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			return book.settlements, book.step("read settlements", "in %s", written(windows))
		}).AnyTimes()
	settlements.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	settlements.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	tiers := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	tiers.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) ([]contractmarketdata.ContractMaintenanceMarginTier, error) {
			return book.tiers, book.step("read margin tiers", "of %s", symbol)
		}).AnyTimes()
	statistics := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	statistics.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	statistics.EXPECT().FindStatisticTimesInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	statistics.EXPECT().FindAtTimes(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	scripts := indicator.NewMockContractIndicatorScriptProxy(controller)
	scripts.EXPECT().ExecuteForEachCandle(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, script string, _ strategyscript.IndicatorResultTypeDomain, candles []contractkcandle.ContractKCandleVo,
			_ strategyscript.StrategyScriptParametersDomain, _ indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			return book.signalsSaid(), book.step("run contract script", "%q over %d candles", script, len(candles))
		}).AnyTimes()

	deps.ContractTradingSymbols, deps.ContractKCandles = contractSymbols, kCandles
	deps.ContractMaintenanceMarginTiers, deps.ContractFundingRateSettlements = tiers, settlements
	deps.ContractBacktests = backtest.NewContractBacktestUseCase(
		kCandles, settlements, statistics, contractSymbols, tiers, scripts,
		contractorderflowtest.NoOrderFlow(book.t), book.now, 1000, 0)
}

func (book *tradeBook) journalLinks(controller *gomock.Controller) *tradejournal.TradeJournalLinkUseCase {
	runRecords := strategybot.NewMockStrategyBotRunRecordRepository(controller)
	runRecords.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, identifier string) (strategybot.StrategyBotRunRecord, bool, error) {
			failure := book.step("read round of link", "%s", identifier)
			if book.round == nil {
				return strategybot.StrategyBotRunRecord{}, false, failure
			}

			return *book.round, true, failure
		}).AnyTimes()
	bots := strategybot.NewMockStrategyBotRepository(controller)
	bots.EXPECT().FindOne(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, id uint) (strategybot.StrategyBot, error) {
		failure := book.step("read bot", "%d", id)
		if failure != nil {
			return strategybot.StrategyBot{}, failure
		}
		if book.bot == nil {
			return strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(id)
		}

		return *book.bot, nil
	}).AnyTimes()

	return tradejournal.NewTradeJournalLinkUseCase(user.NewMockOpaqueIdentifierProxy(book.t), runRecords, bots, "https://console.example")
}

// opens builds the feature around what the book holds and registers its routes.
func (book *tradeBook) opens() {
	controller := gomock.NewController(book.t)
	scripts := strategyscript.NewMockStrategyScriptRepository(book.t)
	scripts.EXPECT().FindOne(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
		return strategyscript.StrategyScript{
			ID: id, OwnerID: bookOwnerID, Script: "the script", ResultType: "signal",
			MarketDataKind: book.strategies[id-bookScriptsBefore].MarketDataKind,
		}, book.step("read script", "%d", id)
	}).Maybe()
	published := strategyscript.NewMockPublishedStrategyScriptRepository(book.t)
	published.EXPECT().FindOne(mock.Anything, mock.Anything).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()
	strategies := book.strategyBook(controller)

	deps := tradejournal.Deps{
		ContractTradeRecords: book.contractRecords(controller), SpotTradeRecords: book.spotRecords(controller),
		TradeTags: book.tradeTags(controller), Settings: book.settings(controller), JournalLinks: book.journalLinks(controller),
		TradingStrategies: strategies, Strategies: tradingstrategy.NewTradingStrategyUseCase(strategies, nil, nil),
		SignalSources: backtest.NewBacktestSignalSourceUseCase(
			strategyscript.NewStrategyScriptAccessUseCase(scripts, published)),
		BacktestTimeAllowance: time.Minute, Now: book.now, RequiresSignIn: testsupport.DoorOpenFor(book.t, bookOwnerID),
	}
	book.spotMarket(controller, &deps)
	book.contractMarket(controller, &deps)

	gin.SetMode(gin.TestMode)
	book.engine = gin.New()
	tradejournal.Register(book.engine, deps)
}

// send sends one request as the owner; the answer keeps its field order, and floats only the digits every machine agrees on.
func (book *tradeBook) send(method string, path string, body string) {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	book.engine.ServeHTTP(recorder, request)

	answer := writtenFloat.ReplaceAllStringFunc(recorder.Body.String(), func(found string) string {
		figure, parseError := strconv.ParseFloat(found[1:], 64)
		if parseError != nil {
			return found
		}

		return found[:1] + strconv.FormatFloat(figure, 'g', 10, 64)
	})
	book.lines = append(book.lines, fmt.Sprintf("%s %s answers %d %s", method, path, recorder.Code, answer))
}
