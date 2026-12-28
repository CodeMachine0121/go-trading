package binance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const waitLimit = 2 * time.Second

// controlRequest is a SUBSCRIBE / UNSUBSCRIBE as the venue received it, tagged with the handshake it arrived on.
type controlRequest struct {
	Method     string   `json:"method"`
	Params     []string `json:"params"`
	Id         int64    `json:"id"`
	ReceivedAt time.Time
	Connection int
}

// scriptedVenue is the real network boundary — an httptest websocket server — answering control requests with a script,
// so the proxy is exercised exactly as against the venue.
type scriptedVenue struct {
	server   *httptest.Server
	requests chan controlRequest

	mutex             sync.Mutex
	handshakes        int
	handshakePaths    []string
	refusedHandshakes map[int]bool
	connections       map[int]*websocket.Conn
	closedByClient    map[int]chan struct{}
}

func acknowledgeEverything(request controlRequest) string {
	return fmt.Sprintf(`{"result":null,"id":%d}`, request.Id)
}

func newScriptedVenue(t *testing.T, answer func(request controlRequest) string) *scriptedVenue {
	t.Helper()

	venue := &scriptedVenue{
		requests:          make(chan controlRequest, 256),
		refusedHandshakes: map[int]bool{},
		connections:       map[int]*websocket.Conn{},
		closedByClient:    map[int]chan struct{}{},
	}
	venue.server = httptest.NewServer(http.HandlerFunc(func(
		responseWriter http.ResponseWriter, request *http.Request,
	) {
		venue.mutex.Lock()
		index := venue.handshakes
		venue.handshakes++
		venue.handshakePaths = append(venue.handshakePaths, request.URL.Path)
		isRefused := venue.refusedHandshakes[index]
		venue.mutex.Unlock()

		if isRefused {
			responseWriter.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		connection, err := websocket.Accept(responseWriter, request, nil)
		if err != nil {
			return
		}
		closed := make(chan struct{})
		venue.mutex.Lock()
		venue.connections[index] = connection
		venue.closedByClient[index] = closed
		venue.mutex.Unlock()
		defer close(closed)
		defer func() { _ = connection.CloseNow() }()

		for {
			_, body, readError := connection.Read(context.Background())
			if readError != nil {
				return
			}

			received := controlRequest{}
			if decodeError := json.Unmarshal(body, &received); decodeError != nil {
				return
			}
			received.ReceivedAt = time.Now()
			received.Connection = index
			venue.requests <- received

			if reply := answer(received); reply != "" {
				_ = connection.Write(context.Background(), websocket.MessageText, []byte(reply))
			}
		}
	}))
	t.Cleanup(func() {
		venue.mutex.Lock()
		for _, connection := range venue.connections {
			_ = connection.CloseNow()
		}
		venue.mutex.Unlock()
		venue.server.Close()
	})

	return venue
}

func (s *scriptedVenue) url() string {
	return "ws" + s.server.URL[len("http"):] + "/ws"
}

func (s *scriptedVenue) refuseHandshake(index int) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.refusedHandshakes[index] = true
}

func (s *scriptedVenue) handshakeCount() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.handshakes
}

func (s *scriptedVenue) acceptedConnections() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return len(s.connections)
}

func (s *scriptedVenue) connection(t *testing.T, index int) *websocket.Conn {
	t.Helper()

	require.Eventually(t, func() bool {
		s.mutex.Lock()
		defer s.mutex.Unlock()

		return s.connections[index] != nil
	}, waitLimit, 5*time.Millisecond, "the venue never accepted connection %d", index)

	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.connections[index]
}

func (s *scriptedVenue) push(t *testing.T, index int, message string) {
	t.Helper()

	require.NoError(t, s.connection(t, index).Write(t.Context(), websocket.MessageText, []byte(message)))
}

func (s *scriptedVenue) closeConnection(t *testing.T, index int) {
	t.Helper()

	_ = s.connection(t, index).CloseNow()
}

func (s *scriptedVenue) connectionClosedByClient(t *testing.T, index int) <-chan struct{} {
	t.Helper()

	s.connection(t, index)
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.closedByClient[index]
}

func (s *scriptedVenue) nextRequest(t *testing.T) controlRequest {
	t.Helper()

	select {
	case request := <-s.requests:
		return request
	case <-time.After(waitLimit):
		require.FailNow(t, "the venue received no request")

		return controlRequest{}
	}
}

func (s *scriptedVenue) requireNoRequest(t *testing.T, quietFor time.Duration) {
	t.Helper()

	select {
	case request := <-s.requests:
		require.FailNow(t, "the venue received an unexpected request", "%+v", request)
	case <-time.After(quietFor):
	}
}

// aKLine includes every field the venue sends, including unread lookalikes ("e"/"E", "t"/"T", "l"/"L"), so the test
// cannot share the code's blind spots.
func aKLine(symbol string, closed bool, low string) string {
	return fmt.Sprintf(`{"e":"kline","E":1788404712345,"s":%q,"k":{
		"t":1788404700000,"T":1788404999999,"s":%q,"i":"1m",
		"f":100,"L":200,"o":"100.5","c":"118.25","h":"120","l":%q,
		"v":"12.5","n":100,"x":%t,"q":"1400.75","V":"7.25","Q":"800.5","B":"0"}}`,
		symbol, symbol, low, closed)
}

func follow(
	t *testing.T, proxy *BinanceLiveMarketDataProxy, symbol string,
) (<-chan livefollow.LiveKCandleVo, context.CancelFunc) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	liveKCandles, err := proxy.FollowKCandles(
		ctx, tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, []string{symbol}))
	require.NoError(t, err)

	return liveKCandles, cancel
}

func receive(t *testing.T, liveKCandles <-chan livefollow.LiveKCandleVo) livefollow.LiveKCandleVo {
	t.Helper()

	select {
	case liveKCandle, isDelivering := <-liveKCandles:
		require.True(t, isDelivering, "the follow ended instead of delivering a candle")

		return liveKCandle
	case <-time.After(waitLimit):
		require.FailNow(t, "no candle arrived")

		return livefollow.LiveKCandleVo{}
	}
}

func requireEnded(t *testing.T, liveKCandles <-chan livefollow.LiveKCandleVo) {
	t.Helper()

	deadline := time.After(waitLimit)
	for {
		select {
		case _, isDelivering := <-liveKCandles:
			if !isDelivering {
				return
			}
		case <-deadline:
			require.FailNow(t, "the follow did not end")
		}
	}
}

func requireClosed(t *testing.T, signal <-chan struct{}, because string) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(waitLimit):
		require.FailNow(t, because)
	}
}

// Quietly following only the first of several symbols would leave the rest looking followed but never moving.
func TestBinanceLiveMarketDataProxy_ThisSourceRefusesAChannelCarryingMoreThanOneSymbol(t *testing.T) {
	testCases := []struct {
		name    string
		symbols []string
	}{
		{name: "兩檔", symbols: []string{"BTCUSDT", "ETHUSDT"}},
		{name: "一檔都沒有", symbols: []string{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewBinanceLiveMarketDataProxy("ws://127.0.0.1:1").
				FollowKCandles(t.Context(),
					tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, testCase.symbols))

			require.Error(t, err)
			assert.Contains(t, err.Error(), "one symbol to a channel")
		})
	}
}

func TestBinanceLiveMarketDataProxy_OneFollowSubscribesToTheOneMinuteCandlesOfThatSymbol(t *testing.T) {
	venue := newScriptedVenue(t, func(request controlRequest) string {
		time.Sleep(100 * time.Millisecond)

		return acknowledgeEverything(request)
	})
	proxy := NewBinanceLiveMarketDataProxy(venue.url())

	startedAt := time.Now()
	liveKCandles, _ := follow(t, proxy, "BTCUSDT")

	assert.GreaterOrEqual(t, time.Since(startedAt), 100*time.Millisecond,
		"跟盤要等來源答應訂閱之後才交回")
	request := venue.nextRequest(t)
	assert.Equal(t, "SUBSCRIBE", request.Method)
	assert.Equal(t, []string{"btcusdt@kline_1m"}, request.Params)
	venue.mutex.Lock()
	assert.Equal(t, []string{"/ws"}, venue.handshakePaths, "連線開在共用位址上，不是單一檔的串流位址")
	venue.mutex.Unlock()

	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	assert.Equal(t, "BTCUSDT", receive(t, liveKCandles).Symbol)
}

func TestBinanceLiveMarketDataProxy_AnotherSymbolSharesTheConnectionWithoutInterruptingTheFirst(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())

	bitcoin, _ := follow(t, proxy, "BTCUSDT")
	ether, _ := follow(t, proxy, "ETHUSDT")

	assert.Equal(t, []string{"btcusdt@kline_1m"}, venue.nextRequest(t).Params)
	assert.Equal(t, []string{"ethusdt@kline_1m"}, venue.nextRequest(t).Params)
	assert.Equal(t, 1, venue.acceptedConnections(), "第二檔應該共用同一條連線")

	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	venue.push(t, 0, aKLine("ETHUSDT", false, "80"))
	assert.Equal(t, "BTCUSDT", receive(t, bitcoin).Symbol, "加開一檔之後原本那一檔繼續有 K 線")
	assert.Equal(t, "ETHUSDT", receive(t, ether).Symbol)
}

func TestBinanceLiveMarketDataProxy_EndingOneFollowUnsubscribesOnlyThatSymbol(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())

	bitcoin, _ := follow(t, proxy, "BTCUSDT")
	ether, stopEther := follow(t, proxy, "ETHUSDT")
	venue.nextRequest(t)
	venue.nextRequest(t)

	stopEther()

	request := venue.nextRequest(t)
	assert.Equal(t, "UNSUBSCRIBE", request.Method)
	assert.Equal(t, []string{"ethusdt@kline_1m"}, request.Params)
	requireEnded(t, ether)
	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	assert.Equal(t, "BTCUSDT", receive(t, bitcoin).Symbol)
}

func TestBinanceLiveMarketDataProxy_ASymbolStillFollowedElsewhereIsNotUnsubscribed(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())

	first, stopFirst := follow(t, proxy, "BTCUSDT")
	second, stopSecond := follow(t, proxy, "BTCUSDT")
	assert.Equal(t, "SUBSCRIBE", venue.nextRequest(t).Method)

	stopFirst()
	requireEnded(t, first)

	venue.requireNoRequest(t, 300*time.Millisecond)
	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	assert.Equal(t, "BTCUSDT", receive(t, second).Symbol)

	stopSecond()
	request := venue.nextRequest(t)
	assert.Equal(t, "UNSUBSCRIBE", request.Method)
	assert.Equal(t, []string{"btcusdt@kline_1m"}, request.Params)
}

func TestBinanceLiveMarketDataProxy_ARefusedSubscriptionFailsOnlyThatFollow(t *testing.T) {
	testCases := []struct {
		name    string
		refusal string
	}{
		{name: "錯誤包在 error 裡", refusal: `{"error":{"code":2,"msg":"Invalid request"},"id":%d}`},
		{name: "錯誤攤平在外層", refusal: `{"code":2,"msg":"Invalid request","id":%d}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			venue := newScriptedVenue(t, func(request controlRequest) string {
				if len(request.Params) == 1 && request.Params[0] == "ethusdt@kline_1m" {
					return fmt.Sprintf(testCase.refusal, request.Id)
				}

				return acknowledgeEverything(request)
			})
			proxy := NewBinanceLiveMarketDataProxy(venue.url())
			bitcoin, _ := follow(t, proxy, "BTCUSDT")

			liveKCandles, err := proxy.FollowKCandles(
				t.Context(), tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, []string{"ETHUSDT"}))

			require.Error(t, err)
			assert.Nil(t, liveKCandles)
			assert.Contains(t, err.Error(), "code 2")
			venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
			assert.Equal(t, "BTCUSDT", receive(t, bitcoin).Symbol, "被拒絕的只有那一檔")
		})
	}
}

func TestBinanceLiveMarketDataProxy_AnUnansweredSubscriptionGivesUpWithTheFollow(t *testing.T) {
	isFirstSubscription := atomic.Bool{}
	isFirstSubscription.Store(true)
	venue := newScriptedVenue(t, func(request controlRequest) string {
		if request.Method == "SUBSCRIBE" && isFirstSubscription.CompareAndSwap(true, false) {
			return ""
		}

		return acknowledgeEverything(request)
	})
	proxy := NewBinanceLiveMarketDataProxy(venue.url())

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	startedAt := time.Now()
	_, err := proxy.FollowKCandles(
		ctx, tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, []string{"BTCUSDT"}))

	require.Error(t, err)
	assert.Less(t, time.Since(startedAt), time.Second, "跟盤結束時就不再等來源回覆")
	assert.Equal(t, "SUBSCRIBE", venue.nextRequest(t).Method)
	request := venue.nextRequest(t)
	assert.Equal(t, "UNSUBSCRIBE", request.Method, "放棄的訂閱也要取消，免得遲到的答應留下沒人看的串流")
	assert.Equal(t, []string{"btcusdt@kline_1m"}, request.Params)

	follow(t, proxy, "BTCUSDT")
	assert.Equal(t, "SUBSCRIBE", venue.nextRequest(t).Method, "下一次跟盤重新訂閱")
}

func TestBinanceLiveMarketDataProxy_ControlMessagesStayWithinTheVenueRate(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())
	follow(t, proxy, "SYMBOL0USDT")

	waitGroup := sync.WaitGroup{}
	for index := 1; index < 10; index++ {
		waitGroup.Go(func() {
			_, err := proxy.FollowKCandles(t.Context(), tradingsymbol.NewLiveFollowChannelVo(
				market.MarketCrypto, []string{fmt.Sprintf("SYMBOL%dUSDT", index)}))
			assert.NoError(t, err)
		})
	}
	waitGroup.Wait()

	received := make([]time.Time, 0, 10)
	for range 10 {
		request := venue.nextRequest(t)
		assert.Equal(t, "SUBSCRIBE", request.Method)
		received = append(received, request.ReceivedAt)
	}
	for index := 0; index+5 < len(received); index++ {
		assert.Greater(t, received[index+5].Sub(received[index]), time.Second,
			"同一條連線一秒內不能送出六則控制訊息")
	}
}

func TestBinanceLiveMarketDataProxy_AConnectionCutEndsEveryFollowOnItAndTheNextFollowRedials(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())
	bitcoin, _ := follow(t, proxy, "BTCUSDT")
	ether, _ := follow(t, proxy, "ETHUSDT")

	venue.closeConnection(t, 0)

	requireEnded(t, bitcoin)
	requireEnded(t, ether)
	follow(t, proxy, "BTCUSDT")
	assert.Equal(t, 2, venue.acceptedConnections(), "斷掉的連線不再使用，下一次跟盤開新連線")
}

func TestBinanceLiveMarketDataProxy_AnUnreadableMessageEndsTheFeed(t *testing.T) {
	testCases := []struct {
		name    string
		message string
	}{
		{name: "根本不是訊息", message: `not json at all`},
		{name: "價格不是數字", message: aKLine("BTCUSDT", false, "約九十")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			venue := newScriptedVenue(t, acknowledgeEverything)
			liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

			venue.push(t, 0, testCase.message)

			select {
			case _, isDelivering := <-liveKCandles:
				assert.False(t, isDelivering, "讀不懂的訊息應該結束這條通道，而不是往下傳半根 K 線")
			case <-time.After(waitLimit):
				require.FailNow(t, "the follow did not end")
			}
		})
	}
}

// The log names the message by the type name it has always had, wherever the type lives.
func TestBinanceLiveMarketDataProxy_AMessageOfAnotherShapeIsLoggedWithTheSameTypeName(t *testing.T) {
	logged := &bytes.Buffer{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	venue.push(t, 0, `[]`)
	requireEnded(t, liveKCandles)

	// Taking the buffer away from the log first makes sure that nothing writes to it while it is read.
	log.SetOutput(os.Stderr)
	assert.Contains(t, logged.String(), "live market data: unreadable message from "+venue.url()+
		": json: cannot unmarshal array into Go value of type marketdata.binanceLiveStreamMessage\n")
}

func TestBinanceLiveMarketDataProxy_AClosedCandleIsNeverDroppedBehindRunningOnes(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	for range 50 {
		venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	}
	venue.push(t, 0, aKLine("BTCUSDT", true, "90"))

	for {
		if receive(t, liveKCandles).Closed {
			return
		}
	}
}

func TestBinanceLiveMarketDataProxy_AnIdleConnectionIsClosedAfterItsGrace(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url(),
		WithIdleConnectionGrace(50*time.Millisecond))
	liveKCandles, stop := follow(t, proxy, "BTCUSDT")

	stop()

	requireEnded(t, liveKCandles)
	requireClosed(t, venue.connectionClosedByClient(t, 0), "沒有任何一檔的連線過了寬限期就要關掉")
	follow(t, proxy, "ETHUSDT")
	assert.Equal(t, 2, venue.acceptedConnections())
}

func TestBinanceLiveMarketDataProxy_SwitchingSymbolsWithinTheGraceReusesTheConnection(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())
	liveKCandles, stop := follow(t, proxy, "BTCUSDT")

	stop()
	requireEnded(t, liveKCandles)
	follow(t, proxy, "ETHUSDT")

	assert.Equal(t, 1, venue.acceptedConnections(), "寬限期內換一檔沿用原本的連線")
}

func TestBinanceLiveMarketDataProxy_AFullConnectionLeadsToANewOne(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url(), WithStreamsPerConnection(2))

	follow(t, proxy, "BTCUSDT")
	follow(t, proxy, "ETHUSDT")
	follow(t, proxy, "SOLUSDT")

	paramsByConnection := map[int][]string{}
	for range 3 {
		request := venue.nextRequest(t)
		paramsByConnection[request.Connection] = append(paramsByConnection[request.Connection], request.Params...)
	}
	assert.ElementsMatch(t, []string{"btcusdt@kline_1m", "ethusdt@kline_1m"}, paramsByConnection[0])
	assert.Equal(t, []string{"solusdt@kline_1m"}, paramsByConnection[1], "滿了的連線不再加檔")
	assert.Equal(t, 2, venue.acceptedConnections())
}

func TestBinanceLiveMarketDataProxy_CancellingTheFollowThatOpenedTheConnectionDoesNotEndIt(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url())
	bitcoin, stopBitcoin := follow(t, proxy, "BTCUSDT")
	ether, _ := follow(t, proxy, "ETHUSDT")

	stopBitcoin()
	requireEnded(t, bitcoin)

	venue.push(t, 0, aKLine("ETHUSDT", false, "80"))
	assert.Equal(t, "ETHUSDT", receive(t, ether).Symbol, "開連線的那一檔結束了，連線還是要留給其他檔")
}

func requireStillOpen(t *testing.T, liveKCandles <-chan livefollow.LiveKCandleVo, because string) {
	t.Helper()

	for {
		select {
		case _, isDelivering := <-liveKCandles:
			require.True(t, isDelivering, because)
		default:
			return
		}
	}
}

func (s *scriptedVenue) nextRequestOn(t *testing.T, index int) controlRequest {
	t.Helper()

	for {
		if request := s.nextRequest(t); request.Connection == index {
			return request
		}
	}
}

func TestBinanceLiveMarketDataProxy_RotationMovesEveryFollowToANewConnectionWithoutEndingThem(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	proxy := NewBinanceLiveMarketDataProxy(venue.url(),
		WithConnectionRotationAge(600*time.Millisecond))
	bitcoin, _ := follow(t, proxy, "BTCUSDT")
	ether, _ := follow(t, proxy, "ETHUSDT")

	request := venue.nextRequestOn(t, 1)

	assert.Equal(t, "SUBSCRIBE", request.Method)
	assert.ElementsMatch(t, []string{"btcusdt@kline_1m", "ethusdt@kline_1m"}, request.Params,
		"新連線一次訂閱每一檔")
	requireClosed(t, venue.connectionClosedByClient(t, 0), "換線之後舊連線要關掉")
	venue.push(t, 1, aKLine("BTCUSDT", false, "90"))
	assert.Equal(t, "BTCUSDT", receive(t, bitcoin).Symbol, "換線之後 K 線從新連線來")
	requireStillOpen(t, ether, "換線不該結束任何一檔")
}

func TestBinanceLiveMarketDataProxy_AFailedRotationKeepsTheOldConnectionServing(t *testing.T) {
	venue := newScriptedVenue(t, func(request controlRequest) string {
		if request.Connection == 2 {
			// Holds the replacement back so the old connection is observably still serving after the failed attempt.
			time.Sleep(300 * time.Millisecond)
		}

		return acknowledgeEverything(request)
	})
	venue.refuseHandshake(1)
	proxy := NewBinanceLiveMarketDataProxy(venue.url(),
		WithConnectionRotationAge(200*time.Millisecond))
	bitcoin, _ := follow(t, proxy, "BTCUSDT")

	require.Eventually(t, func() bool { return venue.handshakeCount() >= 2 }, waitLimit, 5*time.Millisecond)
	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	assert.Equal(t, "BTCUSDT", receive(t, bitcoin).Symbol, "新連線開不起來時舊連線繼續服務")

	request := venue.nextRequestOn(t, 2)
	assert.Equal(t, "SUBSCRIBE", request.Method, "稍後再試一次換線")
	assert.Equal(t, []string{"btcusdt@kline_1m"}, request.Params)
	requireClosed(t, venue.connectionClosedByClient(t, 0), "換線成功之後舊連線要關掉")
	requireStillOpen(t, bitcoin, "換線不該結束跟盤")
}

func TestBinanceLiveMarketDataProxy_ALiveMessageIsNormalizedIntoOneCandle(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	venue.push(t, 0, aKLine("BTCUSDT", true, "90"))
	liveKCandle := receive(t, liveKCandles)

	assert.Equal(t, "BTCUSDT", liveKCandle.Symbol)
	assert.Equal(t, time.UnixMilli(1788404700000).UTC(), liveKCandle.OpenTime)
	assert.Equal(t, "100.5", liveKCandle.Open.String())
	assert.Equal(t, "120", liveKCandle.High.String())
	assert.Equal(t, "90", liveKCandle.Low.String())
	assert.Equal(t, "118.25", liveKCandle.Close.String())
	assert.Equal(t, "12.5", liveKCandle.Volume.String())
	assert.Equal(t, "1400.75", liveKCandle.QuoteVolume.Decimal.String())
	assert.Equal(t, "7.25", liveKCandle.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "800.5", liveKCandle.TakerBuyQuoteVolume.Decimal.String())
	assert.True(t, liveKCandle.Closed, "來源說這一根走完了")
}

// Undeclared keys match their lookalike case-insensitively; the "T" into "t" case is silent and stamps candles one
// interval late.
func TestBinanceLiveMarketDataProxy_TheLookalikeFieldsDoNotLandInEachOther(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))
	liveKCandle := receive(t, liveKCandles)

	assert.Equal(t, time.UnixMilli(1788404700000).UTC(), liveKCandle.OpenTime,
		"起始時間必須是這一根開始的時刻，不是它結束的時刻")
	assert.Equal(t, "90", liveKCandle.Low.String(),
		"最低價必須是最低價，不是最後那一筆成交的編號")
}

// Downstream storage decisions depend on this flag.
func TestBinanceLiveMarketDataProxy_ACandleStillRunningIsReportedAsNotClosed(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	venue.push(t, 0, aKLine("BTCUSDT", false, "90"))

	assert.False(t, receive(t, liveKCandles).Closed)
}

func TestBinanceLiveMarketDataProxy_ASourceThatCannotBeReachedIsReportedImmediately(t *testing.T) {
	testCases := []struct {
		name    string
		baseUrl string
		symbol  string
	}{
		{name: "沒有指定交易標的", baseUrl: "ws://127.0.0.1:1", symbol: "   "},
		{name: "位址無法解讀", baseUrl: "://not a url", symbol: "BTCUSDT"},
		{name: "連不上", baseUrl: "ws://127.0.0.1:1", symbol: "BTCUSDT"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			liveKCandles, err := NewBinanceLiveMarketDataProxy(testCase.baseUrl).
				FollowKCandles(ctx, tradingsymbol.NewLiveFollowChannelVo(market.MarketCrypto, []string{testCase.symbol}))

			require.Error(t, err)
			assert.Nil(t, liveKCandles)
		})
	}
}

// The contract venue's live candle uses the same message, so the contract follow reuses this proxy; pinned against the
// contract venue's spelling.
func TestBinanceLiveMarketDataProxy_AContractVenueLiveCandleIsReadTheSameWay(t *testing.T) {
	venue := newScriptedVenue(t, acknowledgeEverything)
	liveKCandles, _ := follow(t, NewBinanceLiveMarketDataProxy(venue.url()), "BTCUSDT")

	venue.push(t, 0, `{"e":"kline","E":1788404760000,"s":"BTCUSDT","k":{`+
		`"t":1788404700000,"T":1788404759999,"s":"BTCUSDT","i":"1m","f":100,"L":200,`+
		`"o":"64000.1","c":"64000.5","h":"64010","l":"63990","v":"12.5","n":101,"x":false,`+
		`"q":"800006.25","V":"7.25","Q":"464000.9","B":"0"}}`)
	liveKCandle := receive(t, liveKCandles)

	assert.Equal(t, "BTCUSDT", liveKCandle.Symbol)
	assert.Equal(t, time.UnixMilli(1788404700000).UTC(), liveKCandle.OpenTime)
	assert.Equal(t, "64000.1", liveKCandle.Open.String())
	assert.Equal(t, "64010", liveKCandle.High.String())
	assert.Equal(t, "63990", liveKCandle.Low.String())
	assert.Equal(t, "64000.5", liveKCandle.Close.String())
	assert.Equal(t, "12.5", liveKCandle.Volume.String())
	assert.Equal(t, "800006.25", liveKCandle.QuoteVolume.Decimal.String())
	assert.Equal(t, "7.25", liveKCandle.TakerBuyBaseVolume.Decimal.String())
	assert.Equal(t, "464000.9", liveKCandle.TakerBuyQuoteVolume.Decimal.String())
	assert.False(t, liveKCandle.Closed)
}
