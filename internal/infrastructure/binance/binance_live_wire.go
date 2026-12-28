package binance

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

// binanceLiveStreamMessage is every frame the live stream sends, decoded once: a kline event carries "e" and "k", a
// reply to a control request carries "id" and either "result" or a refusal.
type binanceLiveStreamMessage struct {
	EventType string           `json:"e"`
	KLine     binanceLiveKLine `json:"k"`
	Id        *int64           `json:"id"`
	Result    json.RawMessage  `json:"result"`

	// The spot and futures documents show a refusal both nested under "error" and flat as "code"/"msg", so both are
	// read.
	Error   *binanceStreamControlError `json:"error"`
	Code    *int                       `json:"code"`
	Message string                     `json:"msg"`

	// Declared but unread so the number in "E" is not matched case-insensitively into the string "e", which would fail
	// every kline decode.
	EventTimeMilliseconds int64 `json:"E"`
}

// refusal is nil for a yes; the venue's code and message are kept so a refused follow says why.
func (b binanceLiveStreamMessage) refusal() error {
	if b.Error != nil {
		return fmt.Errorf("binance live stream refused the request: code %d: %s",
			b.Error.Code, b.Error.Message)
	}

	if b.Code != nil {
		return fmt.Errorf("binance live stream refused the request: code %d: %s",
			*b.Code, b.Message)
	}

	return nil
}

// streamName is the stream this kline event belongs to, spelled the way it was subscribed.
func (b binanceLiveStreamMessage) streamName() string {
	return strings.ToLower(b.KLine.Symbol) + "@kline_" + kCandleInterval
}

// binanceStreamControlError is a refusal nested under "error" in a control reply.
type binanceStreamControlError struct {
	Code    int    `json:"code"`
	Message string `json:"msg"`
}

// binanceStreamControlRequest asks the venue to add or drop streams on an open connection; the id comes back on the
// reply.
type binanceStreamControlRequest struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	Id     int64    `json:"id"`
}

type binanceLiveKLine struct {
	OpenTimeMilliseconds int64  `json:"t"`
	Symbol               string `json:"s"`
	Open                 string `json:"o"`
	Close                string `json:"c"`
	High                 string `json:"h"`
	Low                  string `json:"l"`
	Volume               string `json:"v"`
	QuoteVolume          string `json:"q"`
	TakerBuyBaseVolume   string `json:"V"`
	TakerBuyQuoteVolume  string `json:"Q"`
	Closed               bool   `json:"x"`

	// Declared but unread so "L" and "T" are not matched case-insensitively into "l" (low) and "t" (open time); the "T"
	// case would silently stamp every candle one interval late.
	CloseTimeMilliseconds int64 `json:"T"`
	LastTradeNumber       int64 `json:"L"`
}

// toLiveKCandleVo converts without validation, since K candle rules are applied later to closed candles only; one
// figure that is not a number fails the whole message rather than leaving a hole.
func (b binanceLiveKLine) toLiveKCandleVo() (livefollow.LiveKCandleVo, error) {
	quoted := [8]string{
		b.Open, b.High, b.Low, b.Close,
		b.Volume, b.QuoteVolume, b.TakerBuyBaseVolume, b.TakerBuyQuoteVolume,
	}
	figures := [8]decimal.Decimal{}
	for index, text := range quoted {
		figure, err := decimal.NewFromString(text)
		if err != nil {
			return livefollow.LiveKCandleVo{}, fmt.Errorf("k candle figure from market source is not a number: %q", text)
		}
		figures[index] = figure
	}

	return livefollow.LiveKCandleVo{
		Symbol:              b.Symbol,
		OpenTime:            time.UnixMilli(b.OpenTimeMilliseconds).UTC(),
		Open:                figures[0],
		High:                figures[1],
		Low:                 figures[2],
		Close:               figures[3],
		Volume:              figures[4],
		QuoteVolume:         decimal.NewNullDecimal(figures[5]),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(figures[6]),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(figures[7]),
		Closed:              b.Closed,
	}, nil
}
