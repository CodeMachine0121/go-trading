package marketdata

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// liveKCandleBufferSize lets the reader run ahead of a busy consumer without an unbounded backlog.
const liveKCandleBufferSize = 16

// BinanceLiveMarketDataProxy carries many follows over a few shared websocket connections, adding and dropping symbols on the open connection so one viewer never interrupts another; each follow is still a channel that closes when its feed ends, and the proxy never retries, since backoff is a domain rule.
type BinanceLiveMarketDataProxy struct {
	baseUrl               string
	streamsPerConnection  int
	idleConnectionGrace   time.Duration
	connectionRotationAge time.Duration

	mutex       sync.Mutex
	connections []*binanceLiveStreamConnection
}

// BinanceLiveMarketDataProxyOption adjusts a connection limit; only tests need one.
type BinanceLiveMarketDataProxyOption func(*BinanceLiveMarketDataProxy)

// WithConnectionRotationAge sets how long a connection serves before it moves to a new socket; zero or less keeps the default.
func WithConnectionRotationAge(connectionRotationAge time.Duration) BinanceLiveMarketDataProxyOption {
	return func(proxy *BinanceLiveMarketDataProxy) {
		if connectionRotationAge > 0 {
			proxy.connectionRotationAge = connectionRotationAge
		}
	}
}

// WithIdleConnectionGrace sets how long a connection with no streams stays open; zero or less keeps the default.
func WithIdleConnectionGrace(idleConnectionGrace time.Duration) BinanceLiveMarketDataProxyOption {
	return func(proxy *BinanceLiveMarketDataProxy) {
		if idleConnectionGrace > 0 {
			proxy.idleConnectionGrace = idleConnectionGrace
		}
	}
}

// WithStreamsPerConnection sets how many streams one connection carries before another is opened; zero or less keeps the default.
func WithStreamsPerConnection(streamsPerConnection int) BinanceLiveMarketDataProxyOption {
	return func(proxy *BinanceLiveMarketDataProxy) {
		if streamsPerConnection > 0 {
			proxy.streamsPerConnection = streamsPerConnection
		}
	}
}

func NewBinanceLiveMarketDataProxy(
	baseUrl string, options ...BinanceLiveMarketDataProxyOption,
) *BinanceLiveMarketDataProxy {
	proxy := &BinanceLiveMarketDataProxy{
		baseUrl:               baseUrl,
		streamsPerConnection:  maxStreamsPerConnection,
		idleConnectionGrace:   idleConnectionGrace,
		connectionRotationAge: connectionRotationAge,
	}
	for _, option := range options {
		option(proxy)
	}

	return proxy
}

// FollowKCandles returns once the venue has acknowledged the symbol's stream, and the channel closes when the follow's context is done or its connection ends; channels with more than one symbol are refused, since one symbol per channel is the plan rule.
func (binanceLiveMarketDataProxy *BinanceLiveMarketDataProxy) FollowKCandles(
	executionContext context.Context, channel tradingsymbol.LiveFollowChannelVo,
) (<-chan livefollow.LiveKCandleVo, error) {
	if len(channel.Symbols) != 1 {
		return nil, fmt.Errorf(
			"follow k candles for %s: this source follows one symbol to a channel, asked for %d",
			channel.Market, len(channel.Symbols))
	}

	trimmedSymbol := strings.TrimSpace(channel.Symbols[0])
	if trimmedSymbol == "" {
		return nil, fmt.Errorf("follow k candles: 請指定交易標的")
	}

	if _, parseError := url.Parse(binanceLiveMarketDataProxy.baseUrl); parseError != nil {
		return nil, fmt.Errorf("follow k candles: %w", parseError)
	}

	streamName := strings.ToLower(trimmedSymbol) + "@kline_" + kCandleInterval

	// A connection can end between being picked and being joined; that alone is worth one more try on a fresh one.
	for attempt := 1; ; attempt++ {
		connection, connectionError := binanceLiveMarketDataProxy.connectionWithRoom(executionContext)
		if connectionError != nil {
			return nil, connectionError
		}

		subscriber, subscribeError := connection.subscribe(executionContext, streamName)
		if errors.Is(subscribeError, errBinanceLiveConnectionEnded) && attempt == 1 {
			continue
		}
		if subscribeError != nil {
			return nil, subscribeError
		}

		return subscriber.liveKCandles, nil
	}
}

// connectionWithRoom is kept apart from FollowKCandles only to scope the proxy mutex: it must be released before subscribing, which waits for the venue.
func (binanceLiveMarketDataProxy *BinanceLiveMarketDataProxy) connectionWithRoom(
	dialContext context.Context,
) (*binanceLiveStreamConnection, error) {
	binanceLiveMarketDataProxy.mutex.Lock()
	defer binanceLiveMarketDataProxy.mutex.Unlock()

	liveConnections := make([]*binanceLiveStreamConnection, 0, len(binanceLiveMarketDataProxy.connections))
	for _, connection := range binanceLiveMarketDataProxy.connections {
		if !connection.isEnded() {
			liveConnections = append(liveConnections, connection)
		}
	}
	binanceLiveMarketDataProxy.connections = liveConnections

	for _, connection := range liveConnections {
		if connection.streamCount() < binanceLiveMarketDataProxy.streamsPerConnection {
			return connection, nil
		}
	}

	connection, dialError := newBinanceLiveStreamConnection(
		dialContext, binanceLiveMarketDataProxy.baseUrl,
		binanceLiveMarketDataProxy.idleConnectionGrace, binanceLiveMarketDataProxy.connectionRotationAge)
	if dialError != nil {
		return nil, dialError
	}
	binanceLiveMarketDataProxy.connections = slices.Concat(liveConnections, []*binanceLiveStreamConnection{connection})

	return connection, nil
}
