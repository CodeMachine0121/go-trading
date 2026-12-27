package backtest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// wholeFeatureNow is after every stretch the requests below replay.
var wholeFeatureNow = time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

// wholeFeatureStorageBreaksOn makes every read that names the symbol fail.
const wholeFeatureStorageBreaksOn = "BROKENUSDT"

var errWholeFeatureStorage = errors.New("storage is away")

// wholeFeatureUnderTest is the feature as the server registers it over mocked storage and scripts, so what a request
// is answered, what it reads, in which order, and what its run writes are seen from outside only.
type wholeFeatureUnderTest struct {
	engine  *gin.Engine
	feature Feature
	// heard is every read and write in the order it happened.
	heard      []string
	heardMutex sync.Mutex
	queued     *BacktestRun
	// activeCount is how many runs the owner already has.
	activeCount int
	// savedResult is the report the run ended with.
	savedResult *BacktestRunResult
	ended       chan struct{}
}

func (fixture *wholeFeatureUnderTest) hear(format string, values ...any) {
	fixture.heardMutex.Lock()
	defer fixture.heardMutex.Unlock()
	fixture.heard = append(fixture.heard, fmt.Sprintf(format, values...))
}

func (fixture *wholeFeatureUnderTest) heardSoFar() []string {
	fixture.heardMutex.Lock()
	defer fixture.heardMutex.Unlock()

	return append([]string{}, fixture.heard...)
}

func wholeFeatureStretch(query kcandle.KCandleQueryDomain, limit int) string {
	return fmt.Sprintf("%s %s..%s limit %d", query.Symbol(),
		query.StartTime().UTC().Format("01-02T15:04:05.999999999"), query.EndTime().UTC().Format("01-02T15:04:05.999999999"), limit)
}

// wholeFeaturePrice is a price that wanders differently for every symbol and is the same in every run.
func wholeFeaturePrice(symbol string, hour int) decimal.Decimal {
	phase := 0.0
	for _, letter := range symbol {
		phase += float64(letter)
	}
	wave := 14*math.Sin(float64(hour)/5+phase) + 6*math.Sin(float64(hour)/1.7+2*phase) + float64(hour%7)/3

	return decimal.NewFromFloat(100 + wave).Round(2)
}

// wholeFeatureSignals trades on whether the close moved more than the threshold over the look-back.
func wholeFeatureSignals(
	script string, closes []float64, parameters strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
) ([]map[string]indicator.IndicatorValueVo, error) {
	switch script {
	case "fails":
		return nil, fmt.Errorf("%w: 第 3 根壞了", strategyscript.ErrIndicatorScriptFailed)
	case "panics":
		panic("the compartment went away")
	}
	lookback, _ := parameters.LookbackCountOf("步")
	threshold, _ := parameters.NumberOf("門檻")
	perBar := make([]map[string]indicator.IndicatorValueVo, 0, len(closes))
	for barIndex, closePrice := range closes {
		signal := position.SignalHold
		if lookback > 0 && barIndex >= lookback {
			switch moved := closePrice - closes[barIndex-lookback]; {
			case moved > threshold:
				signal = position.SignalBuy
			case moved < -threshold:
				signal = position.SignalSell
			}
		}
		perBar = append(perBar, map[string]indicator.IndicatorValueVo{position.SignalIndicatorKey: {Signal: signal}})
		if progress != nil {
			progress.ReplayAdvanced(barIndex+1, len(closes))
		}
	}

	return perBar, nil
}

func wholeFeatureScripts() map[uint]strategyscript.StrategyScript {
	const owner, stranger = testsupport.SignedInViewerID, testsupport.SignedInViewerID + 1
	scripts := map[uint]strategyscript.StrategyScript{
		5:  {OwnerID: owner, Name: "怪市場", Script: "trend", MarketDataKind: "option"},
		6:  {OwnerID: owner, Name: "怪用途", Script: "trend", Usage: "mystery"},
		7:  {OwnerID: owner, Name: "會失敗", Script: "fails"},
		8:  {OwnerID: owner, Name: "合約動能", Script: "trend", MarketDataKind: "contractKCandle"},
		9:  {OwnerID: owner, Name: "動能", Script: "trend"},
		10: {OwnerID: owner, Name: "會崩潰", Script: "panics"},
		77: {OwnerID: owner, Name: "圖表用", Script: "trend", Usage: "chart"},
		90: {OwnerID: stranger, Name: "別人的", Script: "trend"},
		91: {OwnerID: stranger, Name: "別人上架的", Script: "trend"},
		93: {OwnerID: owner, Name: "市集來的", Script: "trend", IsAdoptedFromMarketplace: true},
	}
	for id, script := range scripts {
		script.ID = id
		script.Parameters = []strategyscript.StrategyScriptParameter{
			{StrategyScriptID: id, Name: "步", Kind: "lookbackCount", DefaultValue: 3},
			{StrategyScriptID: id, Name: "門檻", Kind: "number", DefaultValue: 1},
		}
		scripts[id] = script
	}

	return scripts
}

func wholeFeatureStrategies() map[uint]tradingstrategy.TradingStrategy {
	source := func(label string, scriptID uint, interval string, values map[string]float64) tradingstrategy.TradingStrategySignalSource {
		signalSource := tradingstrategy.TradingStrategySignalSource{
			Label: label, StrategyScriptID: scriptID, AggregationInterval: interval}
		for name, value := range values {
			signalSource.ParameterValues = append(signalSource.ParameterValues,
				tradingstrategy.TradingStrategySignalSourceParameterValue{Name: name, Value: value})
		}

		return signalSource
	}
	strategies := map[uint]tradingstrategy.TradingStrategy{
		11: {Name: "快慢一起看", SignalSources: []tradingstrategy.TradingStrategySignalSource{
			source("A", 9, "1h", nil), source("B", 9, "4h", map[string]float64{"步": 2})}},
		12: {Name: "合約快慢", MarketDataKind: "contractKCandle", SignalSources: []tradingstrategy.TradingStrategySignalSource{
			source("A", 8, "1h", nil), source("B", 8, "4h", map[string]float64{"步": 2})}},
		13: {Name: "別人的策略", OwnerID: testsupport.SignedInViewerID + 1,
			SignalSources: []tradingstrategy.TradingStrategySignalSource{source("A", 9, "1h", nil)}},
		14: {Name: "用別人的腳本", SignalSources: []tradingstrategy.TradingStrategySignalSource{source("A", 90, "1h", nil)}},
		15: {Name: "市集腳本配錯參數", SignalSources: []tradingstrategy.TradingStrategySignalSource{
			source("A", 93, "1h", map[string]float64{"沒宣告": 2})}},
		16: {Name: "自己腳本配錯參數", SignalSources: []tradingstrategy.TradingStrategySignalSource{
			source("A", 9, "1h", map[string]float64{"沒宣告": 2})}},
		17: {Name: "用圖表腳本", SignalSources: []tradingstrategy.TradingStrategySignalSource{source("A", 77, "1h", nil)}},
	}
	for id, strategy := range strategies {
		strategy.ID = id
		if strategy.OwnerID == 0 {
			strategy.OwnerID = testsupport.SignedInViewerID
		}
		strategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
			{ID: 10, TradingStrategyID: id, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 13, TradingStrategyID: id, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		}
		if len(strategy.SignalSources) > 1 {
			sellRoot := uint(20)
			strategy.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
				{ID: 10, TradingStrategyID: id, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
				{ID: sellRoot, TradingStrategyID: id, Side: "sell", Operator: "or"},
				{ID: 21, TradingStrategyID: id, Side: "sell", ParentID: &sellRoot, Position: 0, SourceLabel: "A", ExpectedSignal: "sell"},
				{ID: 22, TradingStrategyID: id, Side: "sell", ParentID: &sellRoot, Position: 1, SourceLabel: "B", ExpectedSignal: "sell"},
			}
		}
		strategies[id] = strategy
	}

	return strategies
}

func newWholeFeatureUnderTest(t *testing.T) *wholeFeatureUnderTest {
	t.Helper()
	gin.SetMode(gin.TestMode)
	controller := gomock.NewController(t)
	fixture := &wholeFeatureUnderTest{engine: gin.New(), ended: make(chan struct{})}
	storageOf := func(symbol string) error {
		if symbol == wholeFeatureStorageBreaksOn {
			return errWholeFeatureStorage
		}

		return nil
	}

	scripts, strategies := wholeFeatureScripts(), wholeFeatureStrategies()
	scriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	scriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			fixture.hear("read script %d", id)
			if script, isStored := scripts[id]; isStored {
				return script, nil
			}

			return strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound
		}).Maybe()
	publishedRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedRepository.EXPECT().FindOne(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (strategyscript.PublishedStrategyScript, error) {
			fixture.hear("read publication %d", id)
			if id == 91 {
				return strategyscript.PublishedStrategyScript{StrategyScriptID: id}, nil
			}

			return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
		}).Maybe()
	strategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
	strategyRepository.EXPECT().FindOne(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id uint) (tradingstrategy.TradingStrategy, error) {
			fixture.hear("read strategy %d", id)
			if strategy, isStored := strategies[id]; isStored {
				return strategy, nil
			}

			return tradingstrategy.TradingStrategy{}, tradingstrategy.ErrTradingStrategyNotFound
		}).Maybe()

	tradingSymbols := NewMockTradingSymbolReader(t)
	tradingSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			fixture.hear("read symbol %s", symbol)
			if symbol == "2330" {
				return tradingsymbol.TradingSymbol{Symbol: symbol, Market: "taiwanStock"}, true, nil
			}

			return tradingsymbol.TradingSymbol{}, false, storageOf(symbol)
		}).Maybe()
	kCandles := kcandle.NewMockKCandleRepository(controller)
	kCandles.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]kcandle.KCandle, error) {
			fixture.hear("read candles %s", wholeFeatureStretch(query, limit))
			found := []kcandle.KCandle{}
			for hour := 0; hour < 24*40 && query.Symbol() != "EMPTYUSDT"; hour++ {
				openTime := wholeFeatureNow.Add(time.Duration(hour-24*40) * time.Hour)
				if openTime.Before(query.StartTime()) || openTime.After(query.EndTime()) || len(found) == limit {
					continue
				}
				opened, closed := wholeFeaturePrice(query.Symbol(), hour), wholeFeaturePrice(query.Symbol(), hour+1)
				found = append(found, kcandle.KCandle{Symbol: query.Symbol(), OpenTime: openTime, Open: opened, Close: closed,
					High: decimal.Max(opened, closed).Add(decimal.New(int64(hour%5), -1)),
					Low:  decimal.Min(opened, closed).Sub(decimal.New(int64(hour%3), -1)), Volume: decimal.NewFromInt(int64(10 + hour%9))})
			}

			return found, nil
		}).AnyTimes()

	contractSymbols := NewMockContractTradingSymbolReader(t)
	contractSymbols.EXPECT().FindBySymbol(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.ContractTradingSymbol, bool, error) {
			fixture.hear("read contract %s", symbol)
			if symbol == "UNKNOWNUSDT" {
				return tradingsymbol.ContractTradingSymbol{}, false, nil
			}
			confirmedAt, fundingIntervalHours := wholeFeatureNow, 8

			return tradingsymbol.ContractTradingSymbol{Symbol: symbol,
				TickSize:              decimal.NewNullDecimal(decimal.RequireFromString("0.01")),
				QuantityStep:          decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
				MinimumQuantity:       decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
				MinimumNotional:       decimal.NewNullDecimal(decimal.RequireFromString("5")),
				MaintenanceMarginRate: decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
				LiquidationFeeRate:    decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
				FundingIntervalHours:  &fundingIntervalHours, SpecificationUpdatedAt: &confirmedAt}, true, storageOf(symbol)
		}).Maybe()
	tiers := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller)
	tiers.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) ([]contractmarketdata.ContractMaintenanceMarginTier, error) {
			fixture.hear("read ladder %s", symbol)

			return []contractmarketdata.ContractMaintenanceMarginTier{
				{Symbol: symbol, Tier: 1, NotionalCap: decimal.NewFromInt(50000),
					MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: 50},
				{Symbol: symbol, Tier: 2, NotionalFloor: decimal.NewFromInt(50000), NotionalCap: decimal.NewFromInt(9000000),
					MaintenanceMarginRate: decimal.RequireFromString("0.01"), MaintenanceAmount: decimal.NewFromInt(300), MaximumLeverage: 20},
			}, nil
		}).AnyTimes()
	contractKCandles := contractkcandle.NewMockKCandleContractRepository(controller)
	contractKCandles.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractkcandle.KCandleContract, error) {
			fixture.hear("read contract candles %s", wholeFeatureStretch(query, limit))
			found := []contractkcandle.KCandleContract{}
			for hour := range 24 * 40 {
				openTime := wholeFeatureNow.Add(time.Duration(hour-24*40) * time.Hour)
				if openTime.Before(query.StartTime()) || openTime.After(query.EndTime()) || len(found) == limit {
					continue
				}
				opened, closed := wholeFeaturePrice(query.Symbol(), hour), wholeFeaturePrice(query.Symbol(), hour+1)
				high, low := decimal.Max(opened, closed).Add(decimal.New(int64(hour%5), -1)), decimal.Min(opened, closed).Sub(decimal.New(int64(hour%3), -1))
				found = append(found, contractkcandle.KCandleContract{Symbol: query.Symbol(), OpenTime: openTime,
					Open: opened, Close: closed, High: high, Low: low, Volume: decimal.NewFromInt(int64(10 + hour%9)),
					MarkOpen: opened, MarkClose: closed.Add(decimal.New(int64(hour%4), -2)), MarkHigh: high, MarkLow: low})
			}

			return found, nil
		}).AnyTimes()
	settlementAt := func(symbol string, settlementTime time.Time) contractmarketdata.ContractFundingRateSettlement {
		return contractmarketdata.ContractFundingRateSettlement{Symbol: symbol, SettlementTime: settlementTime,
			FundingRate: decimal.New(int64(settlementTime.YearDay()%5-1), -4), MarkPrice: decimal.NewNullDecimal(decimal.NewFromInt(100))}
	}
	settlements := contractmarketdata.NewMockContractFundingRateSettlementRepository(controller)
	settlements.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractmarketdata.ContractFundingRateSettlement, error) {
			fixture.hear("read settlements %s", wholeFeatureStretch(query, limit))
			found := []contractmarketdata.ContractFundingRateSettlement{}
			for settlementTime := query.StartTime().UTC().Truncate(8 * time.Hour); !settlementTime.After(query.EndTime()); settlementTime = settlementTime.Add(8 * time.Hour) {
				if !settlementTime.Before(query.StartTime()) && len(found) < limit {
					found = append(found, settlementAt(query.Symbol(), settlementTime))
				}
			}

			return found, nil
		}).AnyTimes()
	settlements.EXPECT().FindLatestBefore(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string, cutoff time.Time) (contractmarketdata.ContractFundingRateSettlement, bool, error) {
			fixture.hear("read settlement before %s %s", symbol, cutoff.UTC().Format(time.RFC3339Nano))

			return settlementAt(symbol, cutoff.UTC().Add(-time.Nanosecond).Truncate(8*time.Hour)), true, nil
		}).AnyTimes()
	statistics := contractmarketdata.NewMockContractPositionStatisticRepository(controller)
	statistics.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, query kcandle.KCandleQueryDomain, limit int) ([]contractmarketdata.ContractPositionStatistic, error) {
			fixture.hear("read statistics %s", wholeFeatureStretch(query, limit))

			return []contractmarketdata.ContractPositionStatistic{{Symbol: query.Symbol(), StatisticTime: query.StartTime(),
				OpenInterest: decimal.NewFromInt(70), AccountLongShare: decimal.RequireFromString("0.6")}}, nil
		}).AnyTimes()

	spotScripts := indicator.NewMockIndicatorScriptProxy(t)
	spotScripts.EXPECT().ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain, bars []kcandle.KCandleVo,
			parameters strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			fixture.hear("run %s as %v over %d bars %x with %v heard %t", script, resultType, len(bars),
				sha256.Sum256(fmt.Append(nil, bars)), parameters.ToDtos(), progress != nil)
			closes := make([]float64, 0, len(bars))
			for _, bar := range bars {
				closes = append(closes, bar.Close)
			}

			return wholeFeatureSignals(script, closes, parameters, progress)
		}).Maybe()
	contractScripts := indicator.NewMockContractIndicatorScriptProxy(t)
	contractScripts.EXPECT().ExecuteForEachCandle(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, script string, resultType strategyscript.IndicatorResultTypeDomain, bars []contractkcandle.ContractKCandleVo,
			parameters strategyscript.StrategyScriptParametersDomain, progress indicator.IReplayProgressSink,
		) ([]map[string]indicator.IndicatorValueVo, error) {
			fixture.hear("run contract %s as %v over %d bars %x with %v heard %t", script, resultType, len(bars),
				sha256.Sum256(fmt.Append(nil, bars)), parameters.ToDtos(), progress != nil)
			closes := make([]float64, 0, len(bars))
			for _, bar := range bars {
				closes = append(closes, bar.Close)
			}

			return wholeFeatureSignals(script, closes, parameters, progress)
		}).Maybe()

	fixture.feature = Register(fixture.engine, Deps{
		Scripts:    strategyscript.NewStrategyScriptAccessUseCase(scriptRepository, publishedRepository),
		Strategies: tradingstrategy.NewTradingStrategyUseCase(strategyRepository, nil, nil),
		KCandles:   kCandles, TradingSymbols: tradingSymbols,
		ContractKCandles: contractKCandles, ContractFundingRateSettlements: settlements, ContractPositionStatistics: statistics,
		ContractTradingSymbols: contractSymbols, ContractMaintenanceMarginTiers: tiers,
		ContractOrderFlow: contractorderflowtest.NoOrderFlow(t),
		SpotScripts:       spotScripts, ContractScripts: contractScripts,
		Runs: fixture.runRepository(t), RunResults: fixture.resultRepository(t),
		Transactions: fixture.transactionRepository(t),
		Now:          func() time.Time { return wholeFeatureNow }, Sleep: testsupport.NeverSleeps(t),
		Markets: testsupport.MarketCatalog(), ReplicaName: "replica-a",
		MaxCandleCount: 1000, DefaultWarmupBarCount: 5,
		OnDemandTimeAllowance: time.Minute, RunTimeAllowance: 2 * time.Minute, RunWorkerCount: 1, RunOwnerActiveLimit: 3,
		RunRetention: 48 * time.Hour, RunProgressWriteEveryBars: 40, RunStatusCheckInterval: time.Hour,
		ParameterSweepMaximumCellCount: 12, ParameterSweepTimeAllowance: 3 * time.Minute,
		RequiresSignIn: testsupport.DoorOpenFor(t, testsupport.SignedInViewerID),
	})

	return fixture
}

func (fixture *wholeFeatureUnderTest) runRepository(t *testing.T) *MockBacktestRunRepository {
	runRepository := NewMockBacktestRunRepository(t)
	runRepository.EXPECT().CountActiveByOwner(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ownerID uint) (int, error) {
			fixture.hear("count runs of %d", ownerID)

			return fixture.activeCount, nil
		}).Maybe()
	runRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, run BacktestRun) (BacktestRun, error) {
			fixture.hear("save run %s", wholeFeatureJSON(run))
			run.ID = 31
			fixture.queued = &run

			return run, nil
		}).Maybe()
	runRepository.EXPECT().LockOldestQueued(mock.Anything).RunAndReturn(
		func(context.Context) (BacktestRun, bool, error) {
			if fixture.queued == nil {
				return BacktestRun{}, false, nil
			}
			queued := *fixture.queued
			fixture.queued = nil

			return queued, true, nil
		}).Maybe()
	runRepository.EXPECT().SaveClaim(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, run BacktestRun) error {
		fixture.hear("claim run %d for %s", run.ID, run.ReplicaName)

		return nil
	}).Maybe()
	runRepository.EXPECT().UpdateIfRunning(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, run BacktestRun) (bool, error) {
			run.Request = BacktestRunRequestDto{}
			fixture.hear("write run %s", wholeFeatureJSON(run))

			return true, nil
		}).Maybe()

	return runRepository
}

func (fixture *wholeFeatureUnderTest) resultRepository(t *testing.T) *MockBacktestRunResultRepository {
	resultRepository := NewMockBacktestRunResultRepository(t)
	resultRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, result BacktestRunResult) error {
			fixture.hear("save result")
			fixture.savedResult = &result

			return nil
		}).Maybe()

	return resultRepository
}

// transactionRepository also tells when the run has ended: only its ending is written in a transaction after the claim.
// A run that ends at once frees its worker place, so the queue may be looked at again; that transaction writes nothing.
func (fixture *wholeFeatureUnderTest) transactionRepository(t *testing.T) *MockTransactionRepository {
	transactionRepository := NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).RunAndReturn(
		func(executionContext context.Context, work func(context.Context) error) error {
			heardBefore := fixture.heardSoFar()
			wasClaimed := strings.Contains(strings.Join(heardBefore, "\n"), "claim run")
			workError := work(executionContext)
			if wasClaimed && len(fixture.heardSoFar()) > len(heardBefore) {
				close(fixture.ended)
			}

			return workError
		}).Maybe()

	return transactionRepository
}

// wholeFeatureFraction is a floating-point number of a report. Its last digits depend on the processor, since some
// multiply and add in one step, so a report is compared to ten digits. Amounts of money are quoted, and compared whole.
var wholeFeatureFraction = regexp.MustCompile(`[:\[,]-?\d+(\.\d+)?([eE][-+]?\d+)?\b`)

func wholeFeatureJSON(value any) string {
	encoded, encodeError := json.Marshal(value)
	if encodeError != nil {
		return encodeError.Error()
	}

	return string(encoded)
}

// submitted sends one request and, when it is queued, waits for its run; the text is everything that could be seen of both.
func (fixture *wholeFeatureUnderTest) submitted(t *testing.T, path string, body string) string {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	if recorder.Code == http.StatusAccepted {
		startedCount, claimError := fixture.feature.Runs.RunClaimedBacktests(t.Context())
		require.NoError(t, claimError)
		require.Equal(t, 1, startedCount)
		select {
		case <-fixture.ended:
		case <-time.After(time.Minute):
			require.Fail(t, "the run never ended")
		}
		// Returns once the runner has let go of the run, so nothing is written after the text is read.
		fixture.feature.Runs.StopRunners()
	}

	seen := []string{fmt.Sprintf("%d %s", recorder.Code, recorder.Body.String())}
	seen = append(seen, fixture.heardSoFar()...)
	if fixture.savedResult != nil {
		encoded := wholeFeatureFraction.ReplaceAllStringFunc(wholeFeatureJSON(fixture.savedResult), func(fraction string) string {
			value, parseError := strconv.ParseFloat(fraction[1:], 64)
			require.NoError(t, parseError)

			return fraction[:1] + strconv.FormatFloat(value, 'g', 10, 64)
		})
		seen = append(seen, fmt.Sprintf("result of %d bytes %x", len(encoded), sha256.Sum256([]byte(encoded))))
	}

	return strings.Join(seen, "\n")
}

const (
	wholeFeatureSpot = `"symbol":"BTCUSDT","aggregationInterval":"1h","startTime":"2026-08-10T00:00:00Z",` +
		`"endTime":"2026-08-14T00:00:00Z","initialCapital":"10000","entryCostPercentage":"0.1","slippagePercentage":"0.05",` +
		`"stopLossPercentage":"6","takeProfitPercentage":"9"`
	wholeFeatureContract   = wholeFeatureSpot + `,"leverage":"5"`
	wholeFeatureSweep      = `,"parameterSweep":{"axes":[{"field":"stopLossPercentage","values":["4","8"]},{"field":"takeProfitPercentage","from":"5","to":"15","step":"5"}]}`
	wholeFeatureOneAxis    = `,"parameterSweep":{"axes":[{"field":"stopLossPercentage","values":["4","8"]}]}`
	wholeFeatureWindows    = `,"walkForwardValidation":{"tuningStretchDays":2,"validationStretchDays":1}`
	wholeFeaturePortfolio  = `,"portfolio":{"symbols":["BTCUSDT","ETHUSDT","SOLUSDT"],"weights":["0.5","0.3","0.2"]}`
	wholeFeatureAccumulate = `,"executionMode":"dcaAccumulation","recurringDeposit":{"amount":"500","interval":"weekly","forceDeployDaysBeforeEnd":2},"orderSizing":{"mode":"fixedAmount","value":"300"}`
)

func TestEverySubmissionIsAnsweredReadAndRunTheSameWay(t *testing.T) {
	const spotPath, contractPath = "/backtests", "/contract-backtests"
	const strategyPath, contractStrategyPath = "/trading-strategies/11/backtests", "/trading-strategies/12/contract-backtests"
	fromNothing := `"symbol":"BTCUSDT","aggregationInterval":"1h","startTime":"2026-08-03T00:00:00Z","endTime":"2026-08-20T00:00:00Z","entryCostPercentage":"0.1"`
	named, contractNamed := `{"strategyScriptId":9,`, `{"strategyScriptId":8,`
	replacing := func(body string, replaced string, replacement string) string {
		require.Contains(t, body, replaced)

		return strings.Replace(body, replaced, replacement, 1)
	}
	testCases := []struct {
		name        string
		path        string
		body        string
		activeCount int
	}{
		{name: "spot script", path: spotPath, body: named + wholeFeatureSpot + `}`},
		{name: "spot script opened on the next bar and split", path: spotPath, body: named + wholeFeatureSpot +
			`,"fillTiming":"nextOpen","validationStartTime":"2026-08-12T00:00:00Z"}`},
		{name: "spot script with its knobs turned", path: spotPath, body: named + wholeFeatureSpot +
			`,"parameterValues":[{"name":"步","value":6}]}`},
		{name: "spot script swept", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureSweep + `}`},
		{name: "spot script swept over a knob", path: spotPath, body: named + wholeFeatureSpot +
			`,"parameterSweep":{"axes":[{"field":"strategyScriptParameter","strategyScriptParameterName":"步","values":["2","5"]}]}}`},
		{name: "spot script walked forward", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureSweep +
			`,"walkForwardValidation":{"tuningStretchDays":2,"validationStretchDays":2,"selectionMetric":"maximumDrawdown"}}`},
		{name: "spot script over a portfolio", path: spotPath, body: named + wholeFeatureSpot + wholeFeaturePortfolio + `}`},
		{name: "spot script accumulating", path: spotPath, body: named + fromNothing + wholeFeatureAccumulate + `}`},
		{name: "spot script accumulating over a portfolio", path: spotPath,
			body: named + fromNothing + wholeFeatureAccumulate + wholeFeaturePortfolio + `}`},
		{name: "a portfolio with a symbol that has no candles", path: spotPath, body: named + wholeFeatureSpot +
			`,"portfolio":{"symbols":["BTCUSDT","EMPTYUSDT"],"weights":["0.5","0.5"]}}`},
		{name: "an algorithm of its own", path: spotPath, body: `{"script":"trend","parameters":[{"name":"步","kind":"lookbackCount","defaultValue":4}],` + wholeFeatureSpot + `}`},
		{name: "somebody else's published script", path: spotPath, body: `{"strategyScriptId":91,` + wholeFeatureSpot + `}`},
		{name: "a script that fails", path: spotPath, body: `{"strategyScriptId":7,` + wholeFeatureSpot + `}`},
		{name: "a script that fails in every cell", path: spotPath, body: `{"strategyScriptId":7,` + wholeFeatureSpot + wholeFeatureOneAxis + `}`},
		{name: "a script that fails in every window", path: spotPath, body: `{"strategyScriptId":7,` + wholeFeatureSpot + wholeFeatureOneAxis + wholeFeatureWindows + `}`},
		{name: "a script that panics", path: spotPath, body: `{"strategyScriptId":10,` + wholeFeatureSpot + `}`},
		{name: "a symbol without candles", path: spotPath, body: named + replacing(wholeFeatureSpot, "BTCUSDT", "EMPTYUSDT") + `}`},
		{name: "a symbol that cannot be read", path: spotPath, body: named + replacing(wholeFeatureSpot, "BTCUSDT", wholeFeatureStorageBreaksOn) + `}`},

		{name: "both a script and an algorithm", path: spotPath, body: `{"strategyScriptId":9,"script":"trend"}`},
		{name: "neither a script nor an algorithm", path: spotPath, body: `{` + wholeFeatureSpot + `}`},
		{name: "a script that is not there", path: spotPath, body: `{"strategyScriptId":404,` + wholeFeatureSpot + `}`},
		{name: "somebody else's script", path: spotPath, body: `{"strategyScriptId":90,` + wholeFeatureSpot + `}`},
		{name: "a script of the other market", path: spotPath, body: `{"strategyScriptId":8,` + wholeFeatureSpot + `}`},
		{name: "a script of no known market", path: spotPath, body: `{"strategyScriptId":5,` + wholeFeatureSpot + `}`},
		{name: "a script for the chart", path: spotPath, body: `{"strategyScriptId":77,` + wholeFeatureSpot + `}`},
		{name: "a script of no known use", path: spotPath, body: `{"strategyScriptId":6,` + wholeFeatureSpot + `}`},
		{name: "a knob the script lacks", path: spotPath, body: named + wholeFeatureSpot + `,"parameterValues":[{"name":"沒有","value":6}]}`},
		{name: "the clash is named before the capital", path: spotPath, body: named +
			replacing(wholeFeatureSpot, `"10000"`, `"-1"`) + wholeFeatureAccumulate + wholeFeatureSweep + `}`},
		{name: "accumulating cannot be walked forward", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureAccumulate + wholeFeatureWindows + `}`},
		{name: "a portfolio cannot be swept", path: spotPath, body: named + wholeFeatureSpot + wholeFeaturePortfolio + wholeFeatureSweep + `}`},
		{name: "a portfolio over two markets", path: spotPath, body: named + wholeFeatureSpot + `,"portfolio":{"symbols":["BTCUSDT","2330"],"weights":["0.5","0.5"]}}`},
		{name: "a portfolio that cannot be read", path: spotPath, body: named + wholeFeatureSpot + `,"portfolio":{"symbols":["BTCUSDT","BROKENUSDT"],"weights":["0.5","0.5"]}}`},
		{name: "a portfolio whose shares are off", path: spotPath, body: named + wholeFeatureSpot + `,"portfolio":{"symbols":["BTCUSDT"],"weights":["0.5"]}}`},
		{name: "a portfolio whose capital is refused", path: spotPath, body: named + replacing(wholeFeatureSpot, `"10000"`, `"-1"`) + wholeFeaturePortfolio + `}`},
		{name: "the capital is named before the sweep", path: spotPath, body: named + replacing(wholeFeatureSpot, `"10000"`, `"-1"`) + `,"parameterSweep":{"axes":[]}}`},
		{name: "a sweep without axes", path: spotPath, body: named + wholeFeatureSpot + `,"parameterSweep":{"axes":[]}` + wholeFeatureWindows + `}`},
		{name: "a sweep value refused", path: spotPath, body: named + wholeFeatureSpot + `,"parameterSweep":{"axes":[{"field":"stopLossPercentage","values":["4","-8"]}]}}`},
		{name: "a sweep value refused beside another axis", path: spotPath, body: named + wholeFeatureSpot +
			`,"parameterSweep":{"axes":[{"field":"takeProfitPercentage","values":["5","-1"]},{"field":"stopLossPercentage","values":["4","8"]}]}}`},
		{name: "a sweep of too many cells", path: spotPath, body: named + wholeFeatureSpot + `,"parameterSweep":{"axes":[{"field":"stopLossPercentage","from":"1","to":"20","step":"1"}]}}`},
		{name: "a sweep value is named before the cells are counted", path: spotPath, body: named + wholeFeatureSpot +
			`,"parameterSweep":{"axes":[{"field":"stopLossPercentage","from":"1","to":"4","step":"1"},{"field":"takeProfitPercentage","from":"-1","to":"4","step":"1"}]}}`},
		{name: "a sweep of two axes with too many cells", path: spotPath, body: named + wholeFeatureSpot +
			`,"parameterSweep":{"axes":[{"field":"stopLossPercentage","from":"1","to":"4","step":"1"},{"field":"takeProfitPercentage","from":"1","to":"4","step":"1"}]}}`},
		{name: "a walk-forward without a sweep", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureWindows + `}`},
		{name: "a walk-forward of too many trials", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureSweep + wholeFeatureWindows + `}`},
		{name: "a walk-forward longer than the stretch", path: spotPath, body: named + wholeFeatureSpot + wholeFeatureOneAxis + `,"walkForwardValidation":{"tuningStretchDays":20,"validationStretchDays":1}}`},
		{name: "too many runs already", path: spotPath, body: named + wholeFeatureSpot + `}`, activeCount: 3},

		{name: "contract script", path: contractPath, body: contractNamed + wholeFeatureContract + `}`},
		{name: "contract script short only and split", path: contractPath, body: contractNamed + wholeFeatureContract +
			`,"tradingMode":"shortOnly","fillTiming":"nextOpen","validationStartTime":"2026-08-12T00:00:00Z"}`},
		{name: "contract script without leverage", path: contractPath, body: contractNamed + wholeFeatureSpot + `}`},
		{name: "contract script swept", path: contractPath, body: contractNamed + wholeFeatureContract +
			`,"parameterSweep":{"axes":[{"field":"leverage","values":["2","20"]},{"field":"slippagePercentage","values":["0","0.1"]}]}}`},
		{name: "contract script walked forward", path: contractPath, body: contractNamed + wholeFeatureContract + wholeFeatureOneAxis + wholeFeatureWindows + `}`},
		{name: "contract algorithm of its own", path: contractPath, body: `{"script":"trend",` + wholeFeatureContract + `}`},
		{name: "contract script that is a K candle one", path: contractPath, body: named + wholeFeatureContract + `}`},
		{name: "contract without a script", path: contractPath, body: `{` + wholeFeatureContract + `}`},
		{name: "contract without a specification", path: contractPath, body: contractNamed + replacing(wholeFeatureContract, "BTCUSDT", "UNKNOWNUSDT") + `}`},
		{name: "contract whose rules cannot be read", path: contractPath, body: contractNamed + replacing(wholeFeatureContract, "BTCUSDT", wholeFeatureStorageBreaksOn) + `}`},
		{name: "contract portfolio is refused before its rules are read", path: contractPath, body: contractNamed + wholeFeatureContract + wholeFeaturePortfolio + `}`},
		{name: "contract accumulating is refused before its rules are read", path: contractPath, body: contractNamed + wholeFeatureContract + wholeFeatureAccumulate + wholeFeatureSweep + `}`},
		{name: "contract beyond the ladder", path: contractPath, body: contractNamed + replacing(wholeFeatureContract, `"leverage":"5"`, `"leverage":"80"`) + `}`},
		{name: "contract sweep cell refused", path: contractPath, body: contractNamed + wholeFeatureContract + `,"parameterSweep":{"axes":[{"field":"leverage","values":["2","80"]}]}}`},
		{name: "contract sweep without axes", path: contractPath, body: contractNamed + wholeFeatureContract + `,"parameterSweep":{"axes":[]}}`},
		{name: "contract walk-forward without a sweep", path: contractPath, body: contractNamed + wholeFeatureContract + wholeFeatureWindows + `}`},

		{name: "spot strategy", path: strategyPath, body: `{` + wholeFeatureSpot + `}`},
		{name: "spot strategy split", path: strategyPath, body: `{` + wholeFeatureSpot + `,"validationStartTime":"2026-08-12T00:00:00Z"}`},
		{name: "spot strategy swept", path: strategyPath, body: `{` + wholeFeatureSpot +
			`,"parameterSweep":{"axes":[{"field":"strategyScriptParameter","signalSourceLabel":"B","strategyScriptParameterName":"步","values":["1","3"]}]}}`},
		{name: "spot strategy walked forward", path: strategyPath, body: `{` + wholeFeatureSpot + wholeFeatureOneAxis + wholeFeatureWindows + `}`},
		{name: "spot strategy over a portfolio", path: strategyPath, body: `{` + wholeFeatureSpot + wholeFeaturePortfolio + `}`},
		{name: "spot strategy accumulating over a portfolio", path: strategyPath, body: `{` + fromNothing + wholeFeatureAccumulate + wholeFeaturePortfolio + `}`},
		{name: "spot strategy clash", path: strategyPath, body: `{` + wholeFeatureSpot + wholeFeaturePortfolio + wholeFeatureWindows + `}`},
		{name: "spot strategy refused capital", path: strategyPath, body: `{` + replacing(wholeFeatureSpot, `"10000"`, `"0"`) + wholeFeatureSweep + `}`},
		{name: "spot strategy portfolio that cannot be read", path: strategyPath, body: `{` + wholeFeatureSpot + `,"portfolio":{"symbols":["BTCUSDT","BROKENUSDT"],"weights":["0.5","0.5"]}}`},
		{name: "spot strategy sweep cell refused", path: strategyPath, body: `{` + wholeFeatureSpot + `,"parameterSweep":{"axes":[{"field":"exitCostPercentage","values":["1","-1"]}]}}`},
		{name: "spot strategy walk-forward without a sweep", path: strategyPath, body: `{` + wholeFeatureSpot + wholeFeatureWindows + `}`},
		{name: "spot strategy with too many runs already", path: strategyPath, body: `{` + wholeFeatureSpot + `}`, activeCount: 5},
		{name: "spot replay of a contract strategy", path: "/trading-strategies/12/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "somebody else's strategy", path: "/trading-strategies/13/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "a strategy that is not there", path: "/trading-strategies/404/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "a strategy on somebody else's script", path: "/trading-strategies/14/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "a strategy whose marketplace script lacks the knob", path: "/trading-strategies/15/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "a strategy whose own script lacks the knob", path: "/trading-strategies/16/backtests", body: `{` + wholeFeatureSpot + `}`},
		{name: "a strategy on a chart script", path: "/trading-strategies/17/backtests", body: `{` + wholeFeatureSpot + `}`},

		{name: "contract strategy", path: contractStrategyPath, body: `{` + wholeFeatureContract + `}`},
		{name: "contract strategy long only and split", path: contractStrategyPath, body: `{` + wholeFeatureContract +
			`,"tradingMode":"longOnly","validationStartTime":"2026-08-12T00:00:00Z"}`},
		{name: "contract strategy swept", path: contractStrategyPath, body: `{` + wholeFeatureContract + wholeFeatureSweep + `}`},
		{name: "contract strategy walked forward", path: contractStrategyPath, body: `{` + wholeFeatureContract + wholeFeatureOneAxis + wholeFeatureWindows + `}`},
		{name: "contract strategy facing an unknown way", path: contractStrategyPath, body: `{` + wholeFeatureContract + `,"tradingMode":"sideways"}`},
		{name: "contract strategy portfolio", path: contractStrategyPath, body: `{` + wholeFeatureContract + wholeFeaturePortfolio + `}`},
		{name: "contract strategy whose rules cannot be read", path: contractStrategyPath, body: `{` + replacing(wholeFeatureContract, "BTCUSDT", wholeFeatureStorageBreaksOn) + `}`},
		{name: "contract strategy sweep cell refused", path: contractStrategyPath, body: `{` + wholeFeatureContract + `,"parameterSweep":{"axes":[{"field":"leverage","values":["2","80"]}]}}`},
		{name: "contract strategy walk-forward without a sweep", path: contractStrategyPath, body: `{` + wholeFeatureContract + wholeFeatureWindows + `}`},
		{name: "contract replay of a spot strategy", path: "/trading-strategies/11/contract-backtests", body: `{` + wholeFeatureContract + `}`},
		{name: "contract replay of a strategy that is not there", path: "/trading-strategies/404/contract-backtests", body: `{` + wholeFeatureContract + `}`},
	}

	goldenPath := filepath.Join("testdata", "submissions.golden.txt")
	// Rewriting is only for a new case, never to make a changed answer pass.
	rewritesGolden := os.Getenv("UPDATE_GOLDEN") == "1"
	recorded := map[string]string{}
	if !rewritesGolden {
		golden, readError := os.ReadFile(goldenPath)
		require.NoError(t, readError)
		for _, section := range strings.Split(string(golden), "=== ")[1:] {
			name, seen, _ := strings.Cut(section, "\n")
			recorded[name] = strings.TrimRight(seen, "\n")
		}
		require.Len(t, recorded, len(testCases))
	}
	rewritten := strings.Builder{}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWholeFeatureUnderTest(t)
			fixture.activeCount = testCase.activeCount

			seen := fixture.submitted(t, testCase.path, testCase.body)

			if rewritesGolden {
				rewritten.WriteString("=== " + testCase.name + "\n" + seen + "\n\n")

				return
			}
			assert.Equal(t, recorded[testCase.name], seen)
		})
	}
	if rewritesGolden {
		require.NoError(t, os.WriteFile(goldenPath, []byte(rewritten.String()), 0o600))
	}
}
