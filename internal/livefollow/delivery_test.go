package livefollow

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var followingOpenTime = time.Date(2026, 9, 3, 9, 5, 0, 0, time.UTC)

// streamRecorder guards its body so it can be read while the handler is still writing, which httptest.ResponseRecorder cannot do race-free.
type streamRecorder struct {
	responseHeader http.Header
	mutex          sync.Mutex
	body           strings.Builder
	statusCode     int
	// refusesWrites stands in for a viewer whose connection has already gone.
	refusesWrites atomic.Bool
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{responseHeader: make(http.Header), statusCode: http.StatusOK}
}

func (streamRecorder *streamRecorder) Header() http.Header {
	return streamRecorder.responseHeader
}

func (streamRecorder *streamRecorder) WriteHeader(statusCode int) {
	streamRecorder.mutex.Lock()
	defer streamRecorder.mutex.Unlock()

	streamRecorder.statusCode = statusCode
}

func (streamRecorder *streamRecorder) Write(body []byte) (int, error) {
	if streamRecorder.refusesWrites.Load() {
		return 0, errors.New("connection gone")
	}

	streamRecorder.mutex.Lock()
	defer streamRecorder.mutex.Unlock()

	return streamRecorder.body.Write(body)
}

// Flush is required because the handler flushes after every event and gin assumes a flusher exists.
func (streamRecorder *streamRecorder) Flush() {}

func (streamRecorder *streamRecorder) written() string {
	streamRecorder.mutex.Lock()
	defer streamRecorder.mutex.Unlock()

	return streamRecorder.body.String()
}

// followRouterUnderTest mounts the live route over a follow service whose feed the test controls.
type followRouterUnderTest struct {
	engine       *gin.Engine
	liveKCandles chan LiveKCandleVo
	stop         func()
}

func newFollowRouterUnderTest(
	t *testing.T, followError error, options ...KCandleFollowHandlerOption,
) followRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	liveMarketDataProxy := NewMockLiveMarketDataProxy(mockController)
	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)
	// Storing closed candles is covered by the follow's own tests; here it is just allowed.
	kCandleRepository.EXPECT().Save(gomock.Any(), gomock.Any()).AnyTimes()

	// Atomic because concurrent viewers and the feed may read the clock at the same time.
	var readings atomic.Int64
	now := func() time.Time {
		return followingOpenTime.Add(time.Duration(readings.Add(1)) * time.Minute)
	}

	liveKCandles := make(chan LiveKCandleVo, 4)
	liveMarketDataProxy.EXPECT().FollowKCandles(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, tradingsymbol.LiveFollowChannelVo) (<-chan LiveKCandleVo, error) {
			if followError != nil {
				return nil, followError
			}

			return liveKCandles, nil
		}).AnyTimes()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error) {
			return tradingsymbol.TradingSymbol{
				Symbol: symbol, Market: string(market.MarketCrypto), IsWatched: true,
			}, true, nil
		}).AnyTimes()

	kCandleFollowService := NewKCandleFollowService(
		liveMarketDataProxy, kCandleRepository, tradingSymbolRepository, now,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		time.Nanosecond, time.Hour, 10*time.Millisecond, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(kCandleFollowService.Stop)

	engine := gin.New()
	engine.GET("/k-candles/live", NewKCandleFollowHandler(
		NewKCandleFollowApplication(kCandleFollowService), nil, options...).WatchKCandles)

	return followRouterUnderTest{
		engine:       engine,
		liveKCandles: liveKCandles,
		stop:         kCandleFollowService.Stop,
	}
}

func TestFollowingWithoutASymbolIsRefused(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)

	recorder := httptest.NewRecorder()
	router.engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/k-candles/live", nil))

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "請指定交易標的")
}

func TestFollowingAfterShutdownIsTurnedAway(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)
	router.stop()

	recorder := httptest.NewRecorder()
	router.engine.ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil))

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
}

// Each event carries the candle and which of the three states it is in.
func TestEachUpdateIsWrittenAsOneEvent(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)

	requestContext, endTheRequest := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).
		WithContext(requestContext)
	recorder := newStreamRecorder()

	router.liveKCandles <- LiveKCandleVo{
		Symbol:   "BTCUSDT",
		OpenTime: followingOpenTime,
		Close:    decimal.RequireFromString("118.25"),
		Closed:   true,
	}

	served := make(chan struct{})
	go func() {
		router.engine.ServeHTTP(recorder, request)
		close(served)
	}()

	assert.Eventually(t, func() bool { return strings.Contains(recorder.written(), "data:") },
		2*time.Second, 10*time.Millisecond)
	endTheRequest()

	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("請求結束了，串流卻沒有跟著收掉")
	}

	body := recorder.written()
	assert.Equal(t, "text/event-stream", recorder.Header().Get("Content-Type"))
	assert.Contains(t, body, `"status":"closed"`)
	assert.Contains(t, body, `"symbol":"BTCUSDT"`)
	assert.Contains(t, body, `"close":"118.25"`)
	assert.True(t, strings.HasSuffix(body, "\n\n"), "每一則更新自成一個事件")
}

// serveFollow serves one live request in the background and returns its recorder and a way to end it that waits for the handler to return.
func serveFollow(t *testing.T, router followRouterUnderTest) (*streamRecorder, func()) {
	t.Helper()

	requestContext, endTheRequest := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).
		WithContext(requestContext)
	recorder := newStreamRecorder()

	served := make(chan struct{})
	go func() {
		router.engine.ServeHTTP(recorder, request)
		close(served)
	}()

	end := func() {
		endTheRequest()
		select {
		case <-served:
		case <-time.After(2 * time.Second):
			t.Fatal("請求結束了，串流卻沒有跟著收掉")
		}
	}
	t.Cleanup(endTheRequest)

	return recorder, end
}

func lastEvent(body string) string {
	events := strings.Split(strings.TrimSuffix(body, "\n\n"), "\n\n")

	return events[len(events)-1] + "\n\n"
}

// Viewers of one market get byte-identical events, and the wire shape carries only the update's own fields.
func TestEveryViewerOfOneMarketReceivesTheSameEventBytes(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)

	firstViewer, endFirst := serveFollow(t, router)
	router.liveKCandles <- LiveKCandleVo{
		Symbol: "BTCUSDT", OpenTime: followingOpenTime,
		Close: decimal.RequireFromString("118"),
	}
	require.Eventually(t, func() bool { return strings.Contains(firstViewer.written(), "data:") },
		2*time.Second, 10*time.Millisecond)

	secondViewer, endSecond := serveFollow(t, router)
	require.Eventually(t, func() bool { return strings.Contains(secondViewer.written(), "data:") },
		2*time.Second, 10*time.Millisecond, "後到的觀看者先拿到目前那根")

	router.liveKCandles <- LiveKCandleVo{
		Symbol: "BTCUSDT", OpenTime: followingOpenTime,
		Close: decimal.RequireFromString("118.25"), Closed: true,
	}
	require.Eventually(t, func() bool {
		return strings.Contains(firstViewer.written(), `"status":"closed"`) &&
			strings.Contains(secondViewer.written(), `"status":"closed"`)
	}, 2*time.Second, 10*time.Millisecond)
	endFirst()
	endSecond()

	firstEvent := lastEvent(firstViewer.written())
	assert.Equal(t, firstEvent, lastEvent(secondViewer.written()))
	require.True(t, strings.HasPrefix(firstEvent, "data: "))

	eventJson := []byte(strings.TrimSpace(strings.TrimPrefix(firstEvent, "data: ")))
	var update KCandleFollowUpdateDto
	require.NoError(t, json.Unmarshal(eventJson, &update))
	assert.Equal(t, KCandleFollowStatusClosed, update.Status)
	assert.Equal(t, "118.25", update.KCandle.Close.String())

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(eventJson, &fields))
	assert.ElementsMatch(t, []string{"symbol", "status", "kCandle"}, slices.Collect(maps.Keys(fields)),
		"只有更新本身的欄位上線")
}

// A quiet market still sends bytes now and then, so an idle-timing proxy does not cut the stream.
func TestAQuietStreamIsKeptAliveWithAPingComment(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil, WithHeartbeatInterval(20*time.Millisecond))

	recorder, end := serveFollow(t, router)

	require.Eventually(t, func() bool { return strings.Contains(recorder.written(), ": ping\n\n") },
		2*time.Second, 10*time.Millisecond, "安靜的串流也要定期送出心跳")
	end()

	assert.NotContains(t, recorder.written(), "data:", "心跳不是一則更新")
}

func TestTheFirstUpdateIsNeverPrecededByAPing(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)
	router.liveKCandles <- LiveKCandleVo{
		Symbol: "BTCUSDT", OpenTime: followingOpenTime, Close: decimal.RequireFromString("118"),
	}

	recorder, end := serveFollow(t, router)

	require.Eventually(t, func() bool { return strings.Contains(recorder.written(), "data:") },
		2*time.Second, 10*time.Millisecond)
	end()

	assert.True(t, strings.HasPrefix(recorder.written(), "data: "), "第一筆送出的就是更新")
}

func TestAPingThatCannotBeWrittenEndsTheStream(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil, WithHeartbeatInterval(20*time.Millisecond))
	recorder := newStreamRecorder()
	recorder.refusesWrites.Store(true)

	requestContext, endTheRequest := context.WithCancel(context.Background())
	t.Cleanup(endTheRequest)
	request := httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).
		WithContext(requestContext)

	served := make(chan struct{})
	go func() {
		router.engine.ServeHTTP(recorder, request)
		close(served)
	}()

	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("心跳寫不出去，串流卻沒有結束")
	}
}

func TestTheRequestEndsWhenTheViewerLeaves(t *testing.T) {
	router := newFollowRouterUnderTest(t, nil)

	requestContext, viewerLeaves := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).
		WithContext(requestContext)

	served := make(chan struct{})
	go func() {
		router.engine.ServeHTTP(httptest.NewRecorder(), request)
		close(served)
	}()

	viewerLeaves()

	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("觀看者走了，請求卻沒有結束")
	}
}

// The follow keeps retrying and reports itself stalled over the open stream.
func TestASourceThatRefusesStillOpensTheStream(t *testing.T) {
	router := newFollowRouterUnderTest(t, errors.New("行情來源拒絕連線"))

	requestContext, endTheRequest := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).
		WithContext(requestContext)
	recorder := newStreamRecorder()

	served := make(chan struct{})
	go func() {
		router.engine.ServeHTTP(recorder, request)
		close(served)
	}()

	require.Eventually(t, func() bool { return strings.Contains(recorder.written(), "stalled") },
		2*time.Second, 10*time.Millisecond, "跟不動時觀看者該收到明說停止的更新")
	endTheRequest()
	<-served
}

func TestWatchingASymbolNobodyRegisteredIsAnsweredAsNotFound(t *testing.T) {
	// An unknown symbol is the caller's to fix, so it must not be answered like a system shutting down.
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "2454").
		Return(tradingsymbol.TradingSymbol{}, false, nil)
	now := func() time.Time { return time.Date(2026, 9, 7, 1, 0, 0, 0, time.UTC) }

	kCandleFollowService := NewKCandleFollowService(
		NewMockLiveMarketDataProxy(mockController),
		kcandle.NewMockKCandleRepository(mockController),
		tradingSymbolRepository, now,
		market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
		time.Nanosecond, time.Hour, 10*time.Millisecond, allowingSnapshots(t), time.Second,
	)
	t.Cleanup(kCandleFollowService.Stop)

	engine := gin.New()
	engine.GET("/k-candles/live", NewKCandleFollowHandler(
		NewKCandleFollowApplication(kCandleFollowService), nil).WatchKCandles)

	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/k-candles/live?symbol=2454", nil))

	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

// refusingRecorder stands in for a viewer whose connection goes while an event is being written.
type refusingRecorder struct {
	*streamRecorder
	writesLeft atomic.Int64
}

func (recorder *refusingRecorder) Write(body []byte) (int, error) {
	if recorder.writesLeft.Add(-1) < 0 {
		return 0, errors.New("connection gone")
	}

	return recorder.streamRecorder.Write(body)
}

func TestAnEventThatCannotBeWrittenWholeEndsTheStream(t *testing.T) {
	const event = `{"symbol":"BTCUSDT","status":"forming"`
	testCases := []struct {
		name           string
		writesAccepted int64
		expectedStart  string
	}{
		{name: "gone before the event", writesAccepted: 0, expectedStart: ""},
		{name: "gone before its body", writesAccepted: 1, expectedStart: "data: "},
		{name: "gone before its end", writesAccepted: 2, expectedStart: "data: " + event},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			router := newFollowRouterUnderTest(t, nil)
			router.liveKCandles <- LiveKCandleVo{
				Symbol: "BTCUSDT", OpenTime: followingOpenTime, Close: decimal.RequireFromString("118"),
			}
			recorder := &refusingRecorder{streamRecorder: newStreamRecorder()}
			recorder.writesLeft.Store(testCase.writesAccepted)
			requestContext, endTheRequest := context.WithCancel(context.Background())
			t.Cleanup(endTheRequest)

			served := make(chan struct{})
			go func() {
				router.engine.ServeHTTP(recorder, httptest.NewRequest(
					http.MethodGet, "/k-candles/live?symbol=BTCUSDT", nil).WithContext(requestContext))
				close(served)
			}()

			select {
			case <-served:
			case <-time.After(2 * time.Second):
				t.Fatal("事件寫不出去，串流卻沒有結束")
			}
			assert.True(t, strings.HasPrefix(recorder.written(), testCase.expectedStart))
			assert.Equal(t, testCase.expectedStart == "", recorder.written() == "")
			assert.NotContains(t, recorder.written(), "\n\n")
		})
	}
}

// This update is not one of a follow's, so nothing encoded it before the stream did.
func TestAViewerWithoutAPlaceIsToldInOneEventAndTheStreamStaysOpen(t *testing.T) {
	testBed := newTaiwanFollowTestBed(t, taipeiFollowAt(t, "2026-09-08T10:00:00+08:00"))
	testBed.watching("2330", "2317", "2454")
	require.NoError(t, testBed.service.RefreshFixedFollows(t.Context()))
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/k-candles/live",
		NewKCandleFollowHandler(NewKCandleFollowApplication(testBed.service), nil).WatchKCandles)
	requestContext, endTheRequest := context.WithCancel(context.Background())
	t.Cleanup(endTheRequest)
	recorder := newStreamRecorder()
	served := make(chan struct{})
	go func() {
		engine.ServeHTTP(recorder, httptest.NewRequest(
			http.MethodGet, "/k-candles/live?symbol=2454", nil).WithContext(requestContext))
		close(served)
	}()

	require.Eventually(t, func() bool { return strings.HasSuffix(recorder.written(), "\n\n") },
		2*time.Second, 5*time.Millisecond)
	select {
	case <-served:
		t.Fatal("沒有名額的人還在看，串流卻收掉了")
	case <-time.After(50 * time.Millisecond):
	}
	endTheRequest()
	<-served

	assert.Equal(t, `data: {"symbol":"2454","status":"unavailable","kCandle":{"symbol":"",`+
		`"openTime":"0001-01-01T00:00:00Z","open":"0","high":"0","low":"0","close":"0","volume":"0",`+
		`"quoteVolume":null,"takerBuyBaseVolume":null,"takerBuyQuoteVolume":null}}`+"\n\n", recorder.written())
}

func TestStoppingTheFeatureEndsBothKindsOfFollow(t *testing.T) {
	spot := newFollowTestBed(t, func(string) (<-chan LiveKCandleVo, error) { return newLiveFeed().kCandles, nil })
	contract, _ := oneContractFeed(t)
	spotUpdates, spotError := spot.service.WatchKCandles(t.Context(), "BTCUSDT")
	require.NoError(t, spotError)
	contractUpdates, contractError := contract.service.WatchKCandleContracts(t.Context(), "BTCUSDT")
	require.NoError(t, contractError)

	Feature{
		Spot:     NewKCandleFollowApplication(spot.service),
		Contract: NewKCandleContractFollowApplication(contract.service),
	}.Stop()

	_, isSpotOpen := <-spotUpdates
	_, isContractOpen := <-contractUpdates
	assert.False(t, isSpotOpen)
	assert.False(t, isContractOpen)
}
