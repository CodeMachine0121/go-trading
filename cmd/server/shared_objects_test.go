package main

import (
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/controller"
	"github.com/CodeMachine0121/go-trading/internal/controller/middlewares"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/security"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/requestadmission"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/watchlist"
)

// handlerOwners are the types whose methods answer or guard a route. A handler only shows the name of its owner, so the
// owner's type has to be known here; a type that is missing fails the test.
var handlerOwners = []reflect.Type{
	reflect.TypeFor[*controller.AssistantConversationController](),
	reflect.TypeFor[*controller.AssistantPendingRevisionController](),
	reflect.TypeFor[*backtest.BacktestHandler](),
	reflect.TypeFor[*backtest.BacktestRunHandler](),
	reflect.TypeFor[*binancetradingkey.BinanceTradingKeyHandler](),
	reflect.TypeFor[*chartdrawing.ChartDrawingHandler](),
	reflect.TypeFor[*connectorauthorization.ConnectorAuthorizationHandler](),
	reflect.TypeFor[*contractmarketdata.ContractFundingRateSettlementHandler](),
	reflect.TypeFor[*contractmarketdata.ContractMaintenanceMarginTierHandler](),
	reflect.TypeFor[*contractmarketdata.ContractPositionStatisticHandler](),
	reflect.TypeFor[*tradejournal.ContractTradeRecordHandler](),
	reflect.TypeFor[*tradingsymbol.ContractTradingSymbolHandler](),
	reflect.TypeFor[*watchlist.ContractWatchlistHandler](),
	reflect.TypeFor[*indicator.IndicatorCalculationHandler](),
	reflect.TypeFor[*kcandle.KCandleBackfillHandler](),
	reflect.TypeFor[*contractkcandle.KCandleContractBackfillHandler](),
	reflect.TypeFor[*contractkcandle.KCandleContractHandler](),
	reflect.TypeFor[*contractkcandle.KCandleContractHistorySyncHandler](),
	reflect.TypeFor[*kcandle.KCandleHandler](),
	reflect.TypeFor[*livefollow.KCandleFollowHandler](),
	reflect.TypeFor[*kcandle.KCandleHistorySyncHandler](),
	reflect.TypeFor[*tradejournal.SpotTradeRecordHandler](),
	reflect.TypeFor[*strategybot.StrategyBotHandler](),
	reflect.TypeFor[*strategyscript.StrategyScriptHandler](),
	reflect.TypeFor[*strategyscript.StrategyScriptMarketplaceHandler](),
	reflect.TypeFor[*symbolscreening.SymbolScreeningController](),
	reflect.TypeFor[*telegramdelivery.TelegramDeliveryHandler](),
	reflect.TypeFor[*tradejournal.TradeJournalSettingHandler](),
	reflect.TypeFor[*backtest.TradingStrategyBacktestHandler](),
	reflect.TypeFor[*tradingstrategy.TradingStrategyHandler](),
	reflect.TypeFor[*tradingsymbol.TradingSymbolHandler](),
	reflect.TypeFor[*watchlist.WatchlistHandler](),
	reflect.TypeFor[*user.UserHandler](),
	reflect.TypeFor[*user.AuthenticationMiddleware](),
	reflect.TypeFor[*middlewares.CorsMiddleware](),
	reflect.TypeFor[*requestadmission.LiveStreamLimitMiddleware](),
	reflect.TypeFor[*requestadmission.RequestBodyLimitMiddleware](),
	reflect.TypeFor[*requestadmission.RequestRateLimitMiddleware](),
}

// reachableObjects holds, by type, the addresses of every object some value leads to, private fields included.
type reachableObjects map[reflect.Type]map[uintptr]bool

// reachableFrom follows every pointer, field, element and method value that starts at the pointer root.
func reachableFrom(t *testing.T, root any) reachableObjects {
	t.Helper()
	objects := reachableObjects{}
	objects.follow(t, reflect.ValueOf(root))

	return objects
}

func (objects reachableObjects) follow(t *testing.T, value reflect.Value) {
	t.Helper()
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() || objects[value.Type()][value.Pointer()] {
			return
		}
		if objects[value.Type()] == nil {
			objects[value.Type()] = map[uintptr]bool{}
		}
		objects[value.Type()][value.Pointer()] = true
		objects.follow(t, value.Elem())
	case reflect.Interface:
		objects.follow(t, value.Elem())
	case reflect.Struct:
		// What other libraries keep inside is theirs, except the routes gin keeps.
		packagePath := value.Type().PkgPath()
		if !strings.Contains(packagePath, "go-trading") && !strings.Contains(packagePath, "gin-gonic") && packagePath != "main" {
			return
		}
		for index := range value.NumField() {
			objects.follow(t, value.Field(index))
		}
	case reflect.Slice, reflect.Array:
		for index := range value.Len() {
			objects.follow(t, value.Index(index))
		}
	case reflect.Map:
		for entries := value.MapRange(); entries.Next(); {
			objects.follow(t, entries.Value())
		}
	case reflect.Func:
		if value.Type() == reflect.TypeFor[gin.HandlerFunc]() && !value.IsNil() && value.CanAddr() {
			objects.followHandler(t, value)
		}
	default:
	}
}

// followHandler goes on at the object whose method the handler is. Go keeps such a method value as a pointer to the
// code followed by the object, which reflection does not offer.
func (objects reachableObjects) followHandler(t *testing.T, handler reflect.Value) {
	t.Helper()
	handlerName := functionName(runtime.FuncForPC(handler.Pointer()).Name())
	owner, _, isMethod := strings.Cut(strings.Replace(handlerName, "(*", "", 1), ")")
	if !isMethod {
		return
	}
	for _, ownerType := range handlerOwners {
		if ownerType.Elem().String() != owner {
			continue
		}
		methodValue := *(*unsafe.Pointer)(unsafe.Pointer(handler.UnsafeAddr()))
		receiver := *(*unsafe.Pointer)(unsafe.Add(methodValue, unsafe.Sizeof(uintptr(0))))
		objects.follow(t, reflect.NewAt(ownerType.Elem(), receiver))

		return
	}
	require.Fail(t, "unknown owner of a handler", handlerName)
}

// These objects remember something, limit something or take turns: a second one would remember its own version, double
// the limit or let two do the same work, and nothing else would show it.
func TestRoutesAndBackgroundJobsShareWhatMustExistOnce(t *testing.T) {
	t.Setenv("BACKGROUND_JOBS_ENABLED", "true")
	t.Setenv("CONTRACT_ACCOUNT_API_KEY", "key")
	t.Setenv("CONTRACT_ACCOUNT_API_SECRET", "secret")
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	program := mountProgram(t, engine)
	fromRoutes, fromProgram := reachableFrom(t, engine), reachableFrom(t, &program)

	testCases := []struct {
		name          string
		object        reflect.Type
		expectedCount int
		// isOnlyForRoutes marks what no background job touches.
		isOnlyForRoutes bool
	}{
		{name: "the pace of each venue allowance", object: reflect.TypeFor[*rate.Limiter](), expectedCount: 6},
		{name: "spot summary flight", expectedCount: 1,
			object: reflect.TypeFor[*kcandle.KCandleSummaryFlight[kcandle.KCandleSummaryDay]]()},
		{name: "contract summary flight", expectedCount: 1,
			object: reflect.TypeFor[*kcandle.KCandleSummaryFlight[contractkcandle.KCandleContractSummaryDay]]()},
		{name: "order flow memory", object: reflect.TypeFor[*contractorderflow.ContractOrderFlowMemory](), expectedCount: 1},
		{name: "order flow", object: reflect.TypeFor[*contractorderflow.ContractOrderFlowService](), expectedCount: 1},
		{name: "contract symbol lookup", expectedCount: 1,
			object: reflect.TypeFor[*marketdata.BinanceContractSymbolLookupProxy]()},
		{name: "script compartments", expectedCount: 1,
			object: reflect.TypeFor[*script.IndicatorScriptCompartmentSlots]()},
		{name: "spot ingestion", object: reflect.TypeFor[*kcandle.KCandleIngestionApplication](), expectedCount: 1},
		{name: "spot ingestion service", object: reflect.TypeFor[*kcandle.KCandleIngestionService](), expectedCount: 1},
		{name: "contract ingestion", expectedCount: 1,
			object: reflect.TypeFor[*contractkcandle.KCandleContractIngestionApplication]()},
		{name: "contract ingestion service", expectedCount: 1,
			object: reflect.TypeFor[*contractkcandle.ContractKCandleIngestionService]()},
		{name: "spot follow", object: reflect.TypeFor[*livefollow.KCandleFollowApplication](), expectedCount: 1},
		{name: "spot follow service", object: reflect.TypeFor[*livefollow.KCandleFollowService](), expectedCount: 1},
		{name: "contract follow", object: reflect.TypeFor[*livefollow.KCandleContractFollowApplication](), expectedCount: 1},
		{name: "contract follow service", object: reflect.TypeFor[*livefollow.KCandleContractFollowService](), expectedCount: 1},
		{name: "backtest run", object: reflect.TypeFor[*backtest.BacktestRunApplication](), expectedCount: 1},
		{name: "backtest run service", object: reflect.TypeFor[*backtest.BacktestRunService](), expectedCount: 1},
		{name: "symbol screening", object: reflect.TypeFor[*symbolscreening.SymbolScreeningApplication](), expectedCount: 1},
		{name: "symbol screening run service", object: reflect.TypeFor[*symbolscreening.SymbolScreeningRunService](), expectedCount: 1},
		{name: "bot round", object: reflect.TypeFor[*strategybot.StrategyBotRunApplication](), expectedCount: 1},
		{name: "pending message", object: reflect.TypeFor[*pendingmessage.PendingMessageService](), expectedCount: 1},
		{name: "assistant answer", object: reflect.TypeFor[*service.AssistantConversationService](), expectedCount: 1},
		{name: "user identity memory", object: reflect.TypeFor[*user.UserIdentityMemory](), expectedCount: 1, isOnlyForRoutes: true},
		{name: "verified access tokens", object: reflect.TypeFor[*security.CachingAccessTokenProxy](), expectedCount: 1, isOnlyForRoutes: true},
		{name: "request allowances", object: reflect.TypeFor[*requestadmission.RequestAdmissionService](), expectedCount: 1, isOnlyForRoutes: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Len(t, fromRoutes[testCase.object], testCase.expectedCount)
			if testCase.isOnlyForRoutes {
				assert.Empty(t, fromProgram[testCase.object])

				return
			}
			assert.Equal(t, fromRoutes[testCase.object], fromProgram[testCase.object])
		})
	}
}
