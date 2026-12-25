package controller_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/controller"
)

// Comparing a number such as 1e100000000 takes many seconds and nothing can interrupt it, so it has to be refused while
// the body is read. The controllers here have nothing behind them: a request that got any further would answer 500.
func TestEveryAmountInARequestBodyRefusesANumberTooBigToCalculateWith(t *testing.T) {
	kCandleController := controller.NewKCandleController(nil)
	contractKCandleController := controller.NewKCandleContractController(nil)
	backtestController := controller.NewBacktestController(nil)
	strategyBacktestController := controller.NewTradingStrategyBacktestController(nil)
	strategyBotController := controller.NewStrategyBotController(nil, nil)
	spotTradeController := controller.NewSpotTradeRecordController(nil, nil)
	contractTradeController := controller.NewContractTradeRecordController(nil, nil)
	journalSettingController := controller.NewTradeJournalSettingController(nil)
	screeningController := controller.NewSymbolScreeningController(nil)
	chartDrawingController := controller.NewChartDrawingController(nil)

	kCandleBodies := []string{
		`{"open":%s}`, `{"high":%s}`, `{"low":%s}`, `{"close":%s}`, `{"volume":%s}`,
		`{"quoteVolume":%s}`, `{"takerBuyBaseVolume":%s}`, `{"takerBuyQuoteVolume":%s}`,
	}
	contractKCandleBodies := append([]string{
		`{"markOpen":%s}`, `{"markHigh":%s}`, `{"markLow":%s}`, `{"markClose":%s}`,
		`{"indexOpen":%s}`, `{"indexHigh":%s}`, `{"indexLow":%s}`, `{"indexClose":%s}`,
		`{"premiumIndexOpen":%s}`, `{"premiumIndexHigh":%s}`, `{"premiumIndexLow":%s}`, `{"premiumIndexClose":%s}`,
	}, kCandleBodies...)
	backtestBodies := []string{
		`{"initialCapital":%s}`, `{"positionSizingValue":%s}`, `{"stopLossPercentage":%s}`,
		`{"takeProfitPercentage":%s}`, `{"leverage":%s}`, `{"maintenanceMarginRate":%s}`,
		`{"entryCostPercentage":%s}`, `{"exitCostPercentage":%s}`, `{"slippagePercentage":%s}`,
		`{"recurringDeposit":{"amount":%s}}`, `{"orderSizing":{"value":%s}}`, `{"portfolio":{"weights":[%s]}}`,
		`{"parameterSweep":{"axes":[{"from":%s}]}}`, `{"parameterSweep":{"axes":[{"to":%s}]}}`,
		`{"parameterSweep":{"axes":[{"step":%s}]}}`, `{"parameterSweep":{"axes":[{"values":[%s]}]}}`,
	}
	strategyBotBodies := []string{
		`{"positionPlan":{"capital":%s}}`, `{"positionPlan":{"sizingValue":%s}}`, `{"positionPlan":{"leverage":%s}}`,
		`{"positionPlan":{"stopLossPercentage":%s}}`, `{"positionPlan":{"takeProfitPercentage":%s}}`,
		`{"positionPlan":{"capitalAllocations":[{"allocationPercentage":%s}]}}`,
		`{"autoOrderEntrySlippageTolerancePercentage":%s}`,
	}
	fillBodies := []string{`{"price":%s}`, `{"quantity":%s}`, `{"fee":%s}`}
	fillBatchBodies := []string{
		`{"fills":[{"price":%s}]}`, `{"fills":[{"quantity":%s}]}`, `{"fills":[{"fee":%s}]}`,
	}
	planBodies := []string{`{"plannedStopLossPrice":%s}`, `{"plannedTakeProfitPrice":%s}`}
	screeningProfileBodies := []string{
		`{"leverage":%s}`, `{"entryCostPercentage":%s}`, `{"slippagePercentage":%s}`,
		`{"minimumAverageDailyQuoteVolume":%s}`,
	}

	testCases := []struct {
		method string
		route  string
		target string
		handle gin.HandlerFunc
		bodies []string
	}{
		{http.MethodPost, "/k-candles", "/k-candles", kCandleController.CreateKCandle, kCandleBodies},
		{http.MethodPut, "/k-candles/:symbol/:openTime", "/k-candles/BTCUSDT/2026-09-10T00:00:00Z",
			kCandleController.UpdateKCandle, kCandleBodies},
		{http.MethodPost, "/contract-k-candles", "/contract-k-candles",
			contractKCandleController.CreateKCandleContract, contractKCandleBodies},
		{http.MethodPut, "/contract-k-candles/:symbol/:openTime", "/contract-k-candles/BTCUSDT/2026-09-10T00:00:00Z",
			contractKCandleController.UpdateKCandleContract, contractKCandleBodies},
		{http.MethodPost, "/backtests", "/backtests", backtestController.SubmitBacktest, backtestBodies},
		{http.MethodPost, "/contract-backtests", "/contract-backtests",
			backtestController.SubmitContractBacktest, backtestBodies},
		{http.MethodPost, "/trading-strategies/:id/backtests", "/trading-strategies/1/backtests",
			strategyBacktestController.SubmitTradingStrategyBacktest, backtestBodies},
		{http.MethodPost, "/trading-strategies/:id/contract-backtests", "/trading-strategies/1/contract-backtests",
			strategyBacktestController.SubmitContractTradingStrategyBacktest, backtestBodies},
		{http.MethodPost, "/strategy-bots", "/strategy-bots", strategyBotController.CreateStrategyBot, strategyBotBodies},
		{http.MethodPut, "/strategy-bots/:id", "/strategy-bots/1",
			strategyBotController.UpdateStrategyBot, strategyBotBodies},
		{http.MethodPost, "/spot-trade-records", "/spot-trade-records", spotTradeController.RecordTrade, []string{
			`{"leverage":%s}`, `{"firstBuyFill":{"price":%s}}`, `{"plan":{"plannedStopLossPrice":%s}}`,
			`{"additionalFills":[{"fee":%s}]}`,
		}},
		{http.MethodPost, "/spot-trade-records/:id/fills", "/spot-trade-records/1/fills",
			spotTradeController.AddFill, fillBodies},
		{http.MethodPost, "/spot-trade-records/:id/fills/batch", "/spot-trade-records/1/fills/batch",
			spotTradeController.AddFills, fillBatchBodies},
		{http.MethodPut, "/spot-trade-records/:id/fills/:fillId", "/spot-trade-records/1/fills/1",
			spotTradeController.AmendFill, fillBodies},
		{http.MethodPut, "/spot-trade-records/:id/plan", "/spot-trade-records/1/plan",
			spotTradeController.AmendPlan, planBodies},
		{http.MethodPost, "/contract-trade-records", "/contract-trade-records",
			contractTradeController.RecordTrade, []string{
				`{"leverage":%s}`, `{"firstEntryFill":{"price":%s}}`, `{"plan":{"plannedStopLossPrice":%s}}`,
				`{"additionalFills":[{"fee":%s}]}`,
			}},
		{http.MethodPost, "/contract-trade-records/:id/fills", "/contract-trade-records/1/fills",
			contractTradeController.AddFill, fillBodies},
		{http.MethodPost, "/contract-trade-records/:id/fills/batch", "/contract-trade-records/1/fills/batch",
			contractTradeController.AddFills, fillBatchBodies},
		{http.MethodPut, "/contract-trade-records/:id/fills/:fillId", "/contract-trade-records/1/fills/1",
			contractTradeController.AmendFill, fillBodies},
		{http.MethodPut, "/contract-trade-records/:id/plan", "/contract-trade-records/1/plan",
			contractTradeController.AmendPlan, planBodies},
		{http.MethodPut, "/users/me/trade-journal-settings", "/users/me/trade-journal-settings",
			journalSettingController.SaveFeeRates, []string{`{"makerFeeRate":%s}`, `{"takerFeeRate":%s}`}},
		{http.MethodPost, "/symbol-screening-profiles", "/symbol-screening-profiles",
			screeningController.CreateProfile, screeningProfileBodies},
		{http.MethodPut, "/symbol-screening-profiles/:id", "/symbol-screening-profiles/1",
			screeningController.UpdateProfile, screeningProfileBodies},
		{http.MethodPut, "/users/me/chart-drawings/:market/:symbol", "/users/me/chart-drawings/spot/BTCUSDT",
			chartDrawingController.ReplaceBoard, []string{`{"revision":0,"drawings":[{"anchors":[{"price":%s}]}]}`}},
		{http.MethodPost, "/users/me/chart-drawings/:market/:symbol/assistant-drawings",
			"/users/me/chart-drawings/spot/BTCUSDT/assistant-drawings",
			chartDrawingController.AddAssistantDrawings, []string{`{"drawings":[{"anchors":[{"price":%s}]}]}`}},
	}

	const refusal = "數字位數超出可接受的範圍：有效數字最多 40 位，10 的次方須介於 -30 到 30 之間"
	// These routes word every body they cannot read in their own way.
	refusalsOfTheirOwn := map[string]string{
		"/symbol-screening-profiles":               "篩選設定的格式不正確",
		"/symbol-screening-profiles/:id":           "篩選設定的格式不正確",
		"/users/me/chart-drawings/:market/:symbol": "要整份交回繪圖板，並以 revision 說出是根據第幾版改的（從沒存過給 0）：" + refusal,
	}

	gin.SetMode(gin.TestMode)
	for _, testCase := range testCases {
		engine := gin.New()
		engine.Use(gin.CustomRecovery(func(ginContext *gin.Context, _ any) {
			ginContext.AbortWithStatus(http.StatusInternalServerError)
		}))
		engine.Handle(testCase.method, testCase.route, testCase.handle)

		expectedRefusal := refusal
		if refusalOfItsOwn, hasOne := refusalsOfTheirOwn[testCase.route]; hasOne {
			expectedRefusal = refusalOfItsOwn
		}

		for _, body := range testCase.bodies {
			for _, oversized := range []string{`1e100000000`, `"1e-100000000"`, `"` + strings.Repeat("9", 41) + `"`} {
				t.Run(testCase.method+" "+testCase.route+" "+fmt.Sprintf(body, oversized), func(t *testing.T) {
					response := requestWithoutProof(engine, testCase.method, testCase.target, fmt.Sprintf(body, oversized))

					require.Equal(t, http.StatusBadRequest, response.Code)
					answer := map[string]string{}
					require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
					assert.Equal(t, map[string]string{"message": expectedRefusal}, answer)
				})
			}
		}
	}
}

// A plain decimal reads any number at all, so a new field that used one would quietly bring the problem back.
func TestNoRequestOrAssistantArgumentReadsAnAmountAsAPlainDecimal(t *testing.T) {
	for _, folder := range []string{"../models", "../../application/assistantqueries"} {
		sourcePaths, globError := filepath.Glob(filepath.Join(folder, "*.go"))
		require.NoError(t, globError)
		require.NotEmpty(t, sourcePaths, "found no source in %s", folder)

		for _, sourcePath := range sourcePaths {
			fileSet := token.NewFileSet()
			source, parseError := parser.ParseFile(fileSet, sourcePath, nil, parser.SkipObjectResolution)
			require.NoError(t, parseError)

			ast.Inspect(source, func(node ast.Node) bool {
				var suspect ast.Node
				switch found := node.(type) {
				case *ast.Field:
					if found.Tag != nil {
						suspect = found.Type
					}
				case *ast.CallExpr:
					suspect = found.Fun
				}
				if suspect == nil {
					return true
				}

				ast.Inspect(suspect, func(part ast.Node) bool {
					selector, isSelector := part.(*ast.SelectorExpr)
					if !isSelector {
						return true
					}
					if packageName, isName := selector.X.(*ast.Ident); isName && packageName.Name == "decimal" {
						assert.Fail(t, "read it as a vo.SubmittedDecimalVo", fileSet.Position(selector.Pos()).String())
					}
					return true
				})
				return true
			})
		}
	}
}
