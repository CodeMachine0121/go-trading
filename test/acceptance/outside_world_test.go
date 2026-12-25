//go:build acceptance

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outsideAddresses are the settings that say where a market, an exchange, Telegram or the language model is.
var outsideAddresses = []string{
	"ASSISTANT_BASE_URL", "AUTO_ORDER_CONTRACT_API_BASE_URL", "BINANCE_TRADING_API_BASE_URL",
	"CONTRACT_MARKET_DATA_BASE_URL", "CONTRACT_MARKET_DATA_FUNDING_INFO_URL", "CONTRACT_MARKET_DATA_FUNDING_RATE_URL",
	"CONTRACT_MARKET_DATA_INDEX_PRICE_URL", "CONTRACT_MARKET_DATA_MAINTENANCE_MARGIN_TIER_URL",
	"CONTRACT_MARKET_DATA_MARK_PRICE_URL", "CONTRACT_MARKET_DATA_POSITION_STATISTIC_ARCHIVE_BASE_URL",
	"CONTRACT_MARKET_DATA_PREMIUM_INDEX_URL", "CONTRACT_MARKET_DATA_STATISTICS_BASE_URL",
	"CONTRACT_MARKET_DATA_STREAM_URL", "CONTRACT_MARKET_DATA_SYMBOL_CATALOG_URL", "CONTRACT_ORDER_FLOW_ARCHIVE_BASE_URL",
	"CONTRACT_ORDER_FLOW_TRADES_URL", "MARKET_DATA_BASE_URL", "MARKET_DATA_STREAM_URL", "MARKET_DATA_SYMBOL_CATALOG_URL",
	"TAIWAN_STOCK_HISTORICAL_CANDLES_URL", "TAIWAN_STOCK_INTRADAY_CANDLES_URL", "TAIWAN_STOCK_TICKER_URL",
	"TELEGRAM_API_BASE_URL",
}

// outsideWorld plays everybody the server calls. Each address leads to a path of its own, named after its setting. A
// request nobody expects fails the test: it would have left the machine.
type outsideWorld struct {
	address string

	lock     sync.Mutex
	messages []string
	// assistantReplies are what the language model says next, one per question it is asked.
	assistantReplies []string
}

func newOutsideWorld(t *testing.T) *outsideWorld {
	t.Helper()
	world := &outsideWorld{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		setting, path, _ := strings.Cut(strings.TrimPrefix(request.URL.Path, "/"), "/")
		switch {
		case setting == "MARKET_DATA_SYMBOL_CATALOG_URL":
			symbols := `{"symbols":[{"symbol":"` + request.URL.Query().Get("symbol") + `"}]}`
			if request.URL.Query().Get("symbol") == "NOSUCHUSDT" {
				writer.WriteHeader(http.StatusBadRequest)
				symbols = `{"code":-1121,"msg":"Invalid symbol."}`
			}
			_, _ = io.WriteString(writer, symbols)
		case setting == "CONTRACT_MARKET_DATA_SYMBOL_CATALOG_URL":
			_, _ = io.WriteString(writer, `{"symbols":[{"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL",`+
				`"maintMarginPercent":"2.5000","liquidationFee":"0.012500","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.10"},`+
				`{"filterType":"LOT_SIZE","stepSize":"0.001","minQty":"0.001"},{"filterType":"MIN_NOTIONAL","notional":"100"}]}]}`)
		case setting == "CONTRACT_MARKET_DATA_FUNDING_INFO_URL":
			_, _ = io.WriteString(writer, `[{"symbol":"BTCUSDT","fundingIntervalHours":8}]`)
		case setting == "TAIWAN_STOCK_TICKER_URL":
			_, _ = io.WriteString(writer, `{"symbol":"2330","name":"台積電"}`)
		case setting == "TAIWAN_STOCK_HISTORICAL_CANDLES_URL", setting == "TAIWAN_STOCK_INTRADAY_CANDLES_URL":
			_, _ = io.WriteString(writer, `{"symbol":"2330","data":[]}`)
		case setting == "MARKET_DATA_STREAM_URL", setting == "CONTRACT_MARKET_DATA_STREAM_URL":
			world.streamCandles(writer, request)
		case request.Method == http.MethodGet && slices.Contains([]string{
			"MARKET_DATA_BASE_URL", "CONTRACT_MARKET_DATA_BASE_URL", "CONTRACT_MARKET_DATA_MARK_PRICE_URL",
			"CONTRACT_MARKET_DATA_INDEX_PRICE_URL", "CONTRACT_MARKET_DATA_PREMIUM_INDEX_URL",
			"CONTRACT_MARKET_DATA_FUNDING_RATE_URL", "CONTRACT_MARKET_DATA_STATISTICS_BASE_URL",
		}, setting):
			// A market where nothing was traded.
			_, _ = io.WriteString(writer, `[]`)
		case setting == "TELEGRAM_API_BASE_URL" && strings.HasSuffix(path, "/sendMessage"):
			world.takeMessage(writer, request, path)
		case setting == "BINANCE_TRADING_API_BASE_URL" && path == "sapi/v1/account/apiRestrictions":
			_, _ = io.WriteString(writer, `{"enableSpotAndMarginTrading":true,"enableFutures":true}`)
		case setting == "ASSISTANT_BASE_URL" && path == "v1/messages":
			world.reply(writer)
		default:
			t.Errorf("a request nobody expects: %s %s", request.Method, request.URL)
			writer.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	world.address = server.URL

	return world
}

// Environment leads every address here, and anything an address was forgotten for to a proxy that is not there.
func (world *outsideWorld) Environment() []string {
	environment := []string{"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1"}
	for _, setting := range outsideAddresses {
		address := world.address
		if strings.HasSuffix(setting, "_STREAM_URL") {
			address = strings.Replace(address, "http://", "ws://", 1)
		}
		environment = append(environment, setting+"="+address+"/"+setting)
	}

	return environment
}

// Messages are the texts sent over Telegram, each with who it went to.
func (world *outsideWorld) Messages() []string {
	world.lock.Lock()
	defer world.lock.Unlock()

	return slices.Clone(world.messages)
}

// WillReply makes the language model answer the next questions with these messages, in this order.
func (world *outsideWorld) WillReply(replies ...string) {
	world.lock.Lock()
	defer world.lock.Unlock()
	world.assistantReplies = append(world.assistantReplies, replies...)
}

func (world *outsideWorld) reply(writer http.ResponseWriter) {
	world.lock.Lock()
	defer world.lock.Unlock()
	if len(world.assistantReplies) == 0 {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(writer, `{"id":"msg_1","type":"message","role":"assistant","model":"made-up","content":%s,`+
		`"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":5}}`, world.assistantReplies[0])
	world.assistantReplies = world.assistantReplies[1:]
}

func (world *outsideWorld) takeMessage(writer http.ResponseWriter, request *http.Request, path string) {
	message := struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}{}
	_ = json.NewDecoder(request.Body).Decode(&message)
	if message.ChatID == "404" {
		writer.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(writer, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`)
		return
	}
	world.lock.Lock()
	defer world.lock.Unlock()
	world.messages = append(world.messages, path+" "+message.ChatID+": "+message.Text)
	_, _ = io.WriteString(writer, `{"ok":true}`)
}

// streamCandles says yes to every subscription and then sends the same candle of it again and again.
func (world *outsideWorld) streamCandles(writer http.ResponseWriter, request *http.Request) {
	connection, err := websocket.Accept(writer, request, nil)
	if err != nil {
		return
	}
	defer func() { _ = connection.CloseNow() }()
	ended, end := context.WithCancel(request.Context())
	defer end()
	for {
		control := struct {
			Method string   `json:"method"`
			Params []string `json:"params"`
			ID     int64    `json:"id"`
		}{}
		if wsjson.Read(ended, connection, &control) != nil {
			return
		}
		if connection.Write(ended, websocket.MessageText, fmt.Appendf(nil, `{"result":null,"id":%d}`, control.ID)) != nil {
			return
		}
		if control.Method != "SUBSCRIBE" {
			continue
		}
		for _, stream := range control.Params {
			symbol, _, _ := strings.Cut(stream, "@")
			candle := fmt.Appendf(nil, `{"e":"kline","E":1767225630000,"s":%[1]q,"k":{"t":1767225600000,"T":1767225659999,`+
				`"s":%[1]q,"i":"1m","L":7,"o":"100.5","c":"101.25","h":"102","l":"99","v":"12.5","q":"1260","V":"6","Q":"605","x":false}}`,
				strings.ToUpper(symbol))
			go func() {
				for connection.Write(ended, websocket.MessageText, candle) == nil {
					time.Sleep(200 * time.Millisecond)
				}
			}()
		}
	}
}

// A setting with a real host as its default that is missing here would let the tests reach that host.
func TestEveryOutsideAddressLeadsToTheOutsideWorldOfTheTests(t *testing.T) {
	folder := filepath.Join("..", "..", "internal", "config")
	paths, err := filepath.Glob(filepath.Join(folder, "*.go"))
	require.NoError(t, err)

	found := []string{}
	for _, path := range paths {
		source, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, setting := range regexp.MustCompile(`"([A-Z_]+_URL)"`).FindAllStringSubmatch(string(source), -1) {
			// These two are the service's own, for the links it hands out.
			if setting[1] != "PUBLIC_BASE_URL" && setting[1] != "FRONTEND_BASE_URL" {
				found = append(found, setting[1])
			}
		}
	}

	slices.Sort(found)
	assert.Equal(t, slices.Compact(found), slices.Sorted(slices.Values(outsideAddresses)))
}
