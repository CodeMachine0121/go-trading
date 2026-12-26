package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/controller/models"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/watchlist"
)

// bodyReadingRoutes are the routes that read a body, each with the type it is read into.
var bodyReadingRoutes = []struct {
	route   string
	request any
}{
	{"POST /backtests", backtest.BacktestRequest{}},
	{"POST /chat", models.AssistantAskRequest{}},
	{"POST /contract-backtests", backtest.ContractBacktestRequest{}},
	{"POST /contract-indicator-calculations", indicator.IndicatorCalculationRequest{}},
	{"POST /contract-k-candles", contractkcandle.KCandleContractRequest{}},
	{"PUT /contract-k-candles/:symbol/:openTime", contractkcandle.KCandleContractRequest{}},
	{"POST /contract-k-candles/backfill", kcandle.KCandleBackfillRequest{}},
	{"POST /contract-k-candles/history", kcandle.KCandleHistorySyncRequest{}},
	{"POST /contract-trade-records", tradejournal.ContractTradeRecordRequest{}},
	{"POST /contract-trade-records/:id/fills", tradejournal.ContractTradeFillRequest{}},
	{"PUT /contract-trade-records/:id/fills/:fillId", tradejournal.ContractTradeFillRequest{}},
	{"POST /contract-trade-records/:id/fills/batch", tradejournal.ContractTradeFillBatchRequest{}},
	{"POST /contract-trade-records/:id/notes", tradejournal.ContractTradeNoteRequest{}},
	{"PUT /contract-trade-records/:id/plan", tradejournal.ContractTradePlanRequest{}},
	{"PUT /contract-trade-records/:id/review", tradejournal.ContractTradeReviewRequest{}},
	{"PUT /contract-trade-records/:id/setup-tags", tradejournal.ContractTradeSetupTagsRequest{}},
	{"POST /contract-watchlist", watchlist.ContractWatchlistEntryRequest{}},
	{"POST /indicator-calculations", indicator.IndicatorCalculationRequest{}},
	{"POST /k-candles", kcandle.KCandleRequest{}},
	{"PUT /k-candles/:symbol/:openTime", kcandle.KCandleRequest{}},
	{"POST /k-candles/backfill", kcandle.KCandleBackfillRequest{}},
	{"POST /k-candles/history", kcandle.KCandleHistorySyncRequest{}},
	{"POST /oauth/introspection", connectorauthorization.AccessTokenIntrospectionRequest{}},
	{"POST /oauth/register", connectorauthorization.ConnectorClientRegistrationRequest{}},
	{"POST /oauth/token", connectorauthorization.ConnectorTokenRequest{}},
	{"POST /sessions", user.SignInRequest{}},
	{"POST /sessions/renewal", user.SessionRenewalRequest{}},
	{"POST /sessions/revocation", user.SessionRenewalRequest{}},
	{"POST /spot-trade-records", tradejournal.SpotTradeRecordRequest{}},
	{"POST /spot-trade-records/:id/fills", tradejournal.SpotTradeFillRequest{}},
	{"PUT /spot-trade-records/:id/fills/:fillId", tradejournal.SpotTradeFillRequest{}},
	{"POST /spot-trade-records/:id/fills/batch", tradejournal.SpotTradeFillBatchRequest{}},
	{"POST /spot-trade-records/:id/notes", tradejournal.SpotTradeNoteRequest{}},
	{"PUT /spot-trade-records/:id/plan", tradejournal.SpotTradePlanRequest{}},
	{"PUT /spot-trade-records/:id/review", tradejournal.SpotTradeReviewRequest{}},
	{"PUT /spot-trade-records/:id/setup-tags", tradejournal.SpotTradeSetupTagsRequest{}},
	{"POST /strategy-bots", strategybot.StrategyBotRequest{}},
	{"PUT /strategy-bots/:id", strategybot.StrategyBotRequest{}},
	{"POST /strategy-scripts", strategyscript.StrategyScriptRequest{}},
	{"PUT /strategy-scripts/:id", strategyscript.StrategyScriptRequest{}},
	{"PUT /strategy-scripts/:id/usage", strategyscript.StrategyScriptUsageRequest{}},
	{"POST /symbol-screening-profiles", symbolscreening.SymbolScreeningProfileRequest{}},
	{"PUT /symbol-screening-profiles/:id", symbolscreening.SymbolScreeningProfileRequest{}},
	{"POST /symbol-screening-runs", symbolscreening.SymbolScreeningRunRequest{}},
	{"POST /trading-strategies", tradingstrategy.TradingStrategyRequest{}},
	{"PUT /trading-strategies/:id", tradingstrategy.TradingStrategyRequest{}},
	{"POST /trading-strategies/:id/backtests", backtest.TradingStrategyBacktestRequest{}},
	{"POST /trading-strategies/:id/contract-backtests", backtest.ContractTradingStrategyBacktestRequest{}},
	{"POST /users", user.UserRegistrationRequest{}},
	{"PUT /users/me/binance-trading-key", binancetradingkey.BinanceTradingKeyRequest{}},
	{"PUT /users/me/chart-drawings/:market/:symbol", chartdrawing.ChartDrawingBoardRequest{}},
	{"POST /users/me/chart-drawings/:market/:symbol/assistant-drawings", chartdrawing.AssistantChartDrawingBatchRequest{}},
	{"POST /users/me/password", user.PasswordChangeRequest{}},
	{"PUT /users/me/telegram-delivery", telegramdelivery.TelegramDeliveryRequest{}},
	{"POST /users/me/telegram-delivery/test-message", telegramdelivery.TestMessageRequest{}},
	{"PUT /users/me/trade-journal-settings", tradejournal.TradeJournalSettingRequest{}},
	{"POST /users/me/trade-tags", tradejournal.TradeTagRequest{}},
	{"PUT /users/me/trade-tags/:id", tradejournal.TradeTagRenameRequest{}},
	{"POST /watchlist", watchlist.WatchlistEntryRequest{}},
}

// malformedBodies walks a request type and notes every type of ours it holds.
type malformedBodies struct {
	bodies []string
	seen   map[string]bool
}

// Add notes one body for each place a type of ours can be named in the refusal, and one that names the struct itself.
// place puts a value where the type stands in the whole body.
func (b *malformedBodies) Add(requestType reflect.Type, place func(value string) string, above []reflect.Type) {
	b.seen[requestType.Name()] = true
	hasNamedItself := false
	for field := range requestType.Fields() {
		if field.Anonymous {
			b.Add(field.Type, place, append(above, requestType))
			continue
		}
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if key == "" {
			key = field.Name
		}
		inField := func(value string) string { return place(fmt.Sprintf("{%q:%s}", key, value)) }

		fieldType, isList := field.Type, false
		wordsItsOwnRefusal := func() bool {
			return reflect.PointerTo(fieldType).Implements(reflect.TypeFor[json.Unmarshaler]())
		}
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}
		if wordsItsOwnRefusal() {
			continue
		}
		isNamedHere := strings.Contains(fieldType.PkgPath(), "/internal/")
		if fieldType.Kind() == reflect.Slice {
			fieldType, isList = fieldType.Elem(), true
		}
		if !isNamedHere && !strings.Contains(fieldType.PkgPath(), "/internal/") {
			if !isList && !hasNamedItself {
				hasNamedItself = true
				b.bodies = append(b.bodies, inField("{}"))
			}
			continue
		}
		b.bodies = append(b.bodies, inField("1"))
		if wordsItsOwnRefusal() {
			continue
		}
		inElement := inField
		if isList {
			inElement = func(value string) string { return inField("[" + value + "]") }
			b.bodies = append(b.bodies, inElement("1"))
		}
		if fieldType.Kind() == reflect.Struct && fieldType != requestType && !slices.Contains(above, fieldType) {
			b.Add(fieldType, inElement, append(above, requestType))
		}
	}
}

// Go puts the package and the name of a type into the text a malformed body is refused with, and that text is an answer
// of the API. The recorded answers are frozen: moving or renaming a type must not reach them. The handlers run on their
// own here, because the sign-in in front of them needs a database; a body they could read would answer 500.
func TestAMalformedBodyIsAnsweredWithTheSameTypeNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.CustomRecovery(func(context *gin.Context, _ any) {
		context.AbortWithStatus(http.StatusInternalServerError)
	}), func(context *gin.Context) {
		context.Handler()(context)
		context.Abort()
	})
	mountProgram(t, engine)

	lines := []string{}
	seen := map[string]bool{}
	for _, reading := range bodyReadingRoutes {
		method, path, _ := strings.Cut(reading.route, " ")
		target := strings.NewReplacer(":openTime", "2026-09-10T00:00:00Z", ":market", "spot").Replace(path)
		target = routeParameter.ReplaceAllString(target, "1")

		malformed := malformedBodies{bodies: []string{"[]"}, seen: seen}
		malformed.Add(reflect.TypeOf(reading.request), func(value string) string { return value }, nil)
		for _, body := range malformed.bodies {
			request := httptest.NewRequest(method, target, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusBadRequest, recorder.Code, "%s %s", reading.route, body)
			lines = append(lines, fmt.Sprintf("%s | %s | %d %s", reading.route, body, recorder.Code, recorder.Body))
		}
	}

	assertGolden(t, "wire_type_names.golden.txt", lines)

	declared, bindCount := declaredRequests(t)
	assert.Len(t, declared, 66)
	for _, name := range declared {
		assert.True(t, seen[name], "%s is not reached from any route above", name)
	}
	// Both indicator calculations read their body in one place.
	assert.Equal(t, len(bodyReadingRoutes)-1, bindCount, "a handler that reads a body is missing above")
}

// declaredRequests reads the sources, because reflection cannot list the types of a program: every exported XxxRequest
// that is read from outside, and how many places read a body.
func declaredRequests(t *testing.T) (names []string, bindCount int) {
	t.Helper()
	require.NoError(t, filepath.WalkDir(filepath.Join("..", "..", "internal"), func(path string, _ fs.DirEntry, walkError error) error {
		if walkError != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return walkError
		}
		source, parseError := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if parseError != nil {
			return parseError
		}
		ast.Inspect(source, func(node ast.Node) bool {
			switch found := node.(type) {
			case *ast.SelectorExpr:
				if strings.HasPrefix(found.Sel.Name, "ShouldBind") {
					bindCount++
				}
			case *ast.TypeSpec:
				structure, isStruct := found.Type.(*ast.StructType)
				isRequest := isStruct && found.Name.IsExported() && strings.HasSuffix(found.Name.Name, "Request")
				if isRequest && slices.ContainsFunc(structure.Fields.List, func(field *ast.Field) bool {
					return field.Tag != nil && (strings.Contains(field.Tag.Value, `json:"`) || strings.Contains(field.Tag.Value, `form:"`))
				}) {
					names = append(names, found.Name.Name)
				}
			}
			return true
		})

		return nil
	}))

	return names, bindCount
}
