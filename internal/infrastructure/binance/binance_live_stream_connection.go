package binance

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
)

const (
	// maxStreamsPerConnection stays well under the venue's 1024 so one dropped socket stalls a bounded number of follows.
	maxStreamsPerConnection = 200

	// controlMessagesPerSecond leaves room under the venue's 5 per second, which also counts pong frames.
	controlMessagesPerSecond = 4

	subscribeAckTimeout = 10 * time.Second

	// connectionRotationAge is under the venue's 24-hour cut, so the connection moves to a new socket before it is dropped.
	connectionRotationAge = 23 * time.Hour

	// rotationRetryDelay spaces attempts after a failed rotation; the old socket keeps serving meanwhile.
	rotationRetryDelay = time.Minute

	// idleConnectionGrace lets a viewer switching symbols reuse the socket instead of redialling.
	idleConnectionGrace = time.Minute
)

// errBinanceLiveConnectionEnded tells the proxy the connection it picked ended before the follow joined, so a fresh one should be tried.
var errBinanceLiveConnectionEnded = errors.New("follow k candles: the shared live connection ended")

// binanceLiveStreamConnection is one logical connection to the venue: it keeps the stream registry and pending replies, and outlives the sockets swapped beneath it.
type binanceLiveStreamConnection struct {
	baseUrl     string
	idleGrace   time.Duration
	rotationAge time.Duration

	// connectionContext bounds every socket and goroutine of this connection, never a follow's context.
	connectionContext context.Context
	cancel            context.CancelFunc
	ended             chan struct{}
	endOnce           sync.Once

	// Ids stay unique across socket swaps, so a late reply can never be mistaken for a newer request.
	nextRequestId  atomic.Int64
	nextGeneration atomic.Int64

	mutex          sync.Mutex
	current        *binanceLiveStreamSocket
	streams        map[string]*binanceLiveStreamSubscription
	pendingReplies map[int64]*binanceLiveStreamSubscription // a nil subscription is a fire-and-forget UNSUBSCRIBE
	idleTimer      *time.Timer
	idleRound      int64
	rotationTimer  *time.Timer

	// rotationAnswer receives the venue's answer to the replacement socket's SUBSCRIBE; nil when no rotation waits.
	rotationRequestId int64
	rotationAnswer    chan error
}

// newBinanceLiveStreamConnection dials with the caller's context, which bounds the handshake only; the connection itself lives until it is idle or its socket fails.
func newBinanceLiveStreamConnection(
	dialContext context.Context, baseUrl string, idleGrace time.Duration, rotationAge time.Duration,
) (*binanceLiveStreamConnection, error) {
	connectionContext, cancel := context.WithCancel(context.Background())
	connection := &binanceLiveStreamConnection{
		baseUrl:           baseUrl,
		idleGrace:         idleGrace,
		rotationAge:       rotationAge,
		connectionContext: connectionContext,
		cancel:            cancel,
		ended:             make(chan struct{}),
		streams:           map[string]*binanceLiveStreamSubscription{},
		pendingReplies:    map[int64]*binanceLiveStreamSubscription{},
	}

	socket, dialError := connection.dial(dialContext)
	if dialError != nil {
		cancel()

		return nil, dialError
	}
	connection.mutex.Lock()
	connection.current = socket
	connection.rotationTimer = time.AfterFunc(rotationAge, connection.rotate)
	connection.mutex.Unlock()
	connection.start(socket)

	return connection, nil
}

// dial opens a socket that is not yet serving; the caller installs it before starting it, so it never reports to a connection that does not know it.
func (b *binanceLiveStreamConnection) dial(
	dialContext context.Context,
) (*binanceLiveStreamSocket, error) {
	webSocket, _, dialError := websocket.Dial(dialContext, b.baseUrl, nil) //nolint:bodyclose // the library documents that this response body never needs closing
	if dialError != nil {
		return nil, fmt.Errorf("follow k candles from %s: %w", b.baseUrl, dialError)
	}

	socketContext, cancel := context.WithCancel(b.connectionContext)

	return &binanceLiveStreamSocket{
		connection:    webSocket,
		generation:    b.nextGeneration.Add(1),
		pacer:         venuehttp.NewRequestPacer(controlMessagesPerSecond * 60),
		socketContext: socketContext,
		cancel:        cancel,
		outboxSignal:  make(chan struct{}, 1),
		ended:         make(chan struct{}),
	}, nil
}

// start runs the socket's writer and reader; both stop when the socket or the connection ends.
func (b *binanceLiveStreamConnection) start(socket *binanceLiveStreamSocket) {
	go socket.write()
	go socket.read(b)
}

// streamCount lets the proxy keep each connection under its stream cap.
func (b *binanceLiveStreamConnection) streamCount() int {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	return len(b.streams)
}

// isEnded never blocks, so the proxy can sweep ended connections under its own mutex.
func (b *binanceLiveStreamConnection) isEnded() bool {
	select {
	case <-b.ended:
		return true
	default:
		return false
	}
}

// subscribe returns a follow only once the venue has acknowledged its stream, so a channel handed to the domain is a channel that will carry candles; a refusal, a silent venue or a cancelled follow fails this follow alone.
func (b *binanceLiveStreamConnection) subscribe(
	followContext context.Context, streamName string,
) (*binanceLiveStreamSubscriber, error) {
	b.mutex.Lock()
	if b.isEnded() {
		b.mutex.Unlock()

		return nil, errBinanceLiveConnectionEnded
	}
	b.idleRound++
	if b.idleTimer != nil {
		b.idleTimer.Stop()
	}

	subscription, isFollowed := b.streams[streamName]
	if !isFollowed {
		subscription = &binanceLiveStreamSubscription{
			streamName:   streamName,
			subscribers:  map[*binanceLiveStreamSubscriber]struct{}{},
			acknowledged: make(chan struct{}),
		}
		b.streams[streamName] = subscription
		subscription.requestId = b.nextRequestId.Add(1)
		b.pendingReplies[subscription.requestId] = subscription
		b.current.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: []string{streamName}, Id: subscription.requestId,
		})
	}
	subscription.waiters++
	b.mutex.Unlock()

	answerTimer := time.NewTimer(subscribeAckTimeout)
	defer answerTimer.Stop()

	waitError := error(nil)
	select {
	case <-subscription.acknowledged:
	case <-followContext.Done():
		waitError = fmt.Errorf("follow k candles %s: %w", streamName, followContext.Err())
	case <-b.ended:
		waitError = errBinanceLiveConnectionEnded
	case <-answerTimer.C:
		waitError = fmt.Errorf("follow k candles %s: the source did not answer the subscription within %s",
			streamName, subscribeAckTimeout)
	}

	b.mutex.Lock()
	defer b.mutex.Unlock()

	subscription.waiters--
	// Checked under the mutex because end collects subscribers under it: joining after that would leave a channel nobody closes.
	if waitError == nil && b.isEnded() {
		waitError = errBinanceLiveConnectionEnded
	}
	if waitError == nil && subscription.isRefused {
		waitError = subscription.refusal
	}
	if waitError != nil {
		if subscription.isUnused() {
			b.remove(subscription)
		}

		return nil, waitError
	}

	subscriber := &binanceLiveStreamSubscriber{
		followContext: followContext,
		liveKCandles:  make(chan livefollow.LiveKCandleVo, liveKCandleBufferSize),
	}
	subscription.subscribers[subscriber] = struct{}{}

	go func() {
		select {
		case <-followContext.Done():
		case <-b.ended:
		}

		// The venue is told only when nobody else follows or waits for that stream.
		b.mutex.Lock()
		delete(subscription.subscribers, subscriber)
		if subscription.isUnused() {
			b.remove(subscription)
		}
		b.mutex.Unlock()

		subscriber.end()
	}()

	return subscriber, nil
}

// remove forgets a stream, unsubscribing it unless the venue refused it — also after a timeout, so a late yes cannot leave an orphan stream — and starts the idle grace once nothing is left. Callers hold the mutex.
func (b *binanceLiveStreamConnection) remove(subscription *binanceLiveStreamSubscription) {
	// An ended connection has nothing to tell the venue and nothing to keep idle.
	if b.isEnded() || b.streams[subscription.streamName] != subscription {
		return
	}
	delete(b.streams, subscription.streamName)
	delete(b.pendingReplies, subscription.requestId)

	if !subscription.isRefused {
		requestId := b.nextRequestId.Add(1)
		b.pendingReplies[requestId] = nil
		b.current.send(binanceStreamControlRequest{
			Method: "UNSUBSCRIBE", Params: []string{subscription.streamName}, Id: requestId,
		})
	}

	if len(b.streams) > 0 {
		return
	}
	b.idleRound++
	idleRound := b.idleRound
	b.idleTimer = time.AfterFunc(b.idleGrace, func() {
		b.mutex.Lock()
		isStillIdle := b.idleRound == idleRound && len(b.streams) == 0
		b.mutex.Unlock()

		if isStillIdle {
			b.end()
		}
	})
}

// reportReply resolves the request the venue answered; unknown ids, such as one already given up on, are ignored.
func (b *binanceLiveStreamConnection) reportReply(message binanceLiveStreamMessage) {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	if b.rotationAnswer != nil && *message.Id == b.rotationRequestId {
		b.rotationAnswer <- message.refusal()
		b.rotationAnswer = nil

		return
	}

	subscription, isPending := b.pendingReplies[*message.Id]
	if !isPending {
		return
	}
	delete(b.pendingReplies, *message.Id)

	refusal := message.refusal()
	if subscription == nil {
		if refusal != nil {
			log.Printf("live market data: %s: unsubscribe: %v", b.baseUrl, refusal)
		}

		return
	}

	if refusal == nil {
		subscription.acknowledge()

		return
	}
	subscription.refuse(fmt.Errorf("follow k candles %s: %w", subscription.streamName, refusal))
	b.remove(subscription)
}

// reportKLine fans a candle out to the stream's follows; a candle from a socket already rotated out is dropped, since its replacement carries the same stream. Delivery happens outside the mutex because a closed candle may wait for a slow follow.
func (b *binanceLiveStreamConnection) reportKLine(
	liveKCandle livefollow.LiveKCandleVo, streamName string, generation int64,
) {
	b.mutex.Lock()
	subscription, isFollowed := b.streams[streamName]
	if !isFollowed || b.isEnded() || generation != b.current.generation {
		b.mutex.Unlock()

		return
	}
	subscribers := make([]*binanceLiveStreamSubscriber, 0, len(subscription.subscribers))
	for subscriber := range subscription.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	b.mutex.Unlock()

	for _, subscriber := range subscribers {
		subscriber.deliver(liveKCandle, b.ended)
	}
}

// reportSocketEnded ends the connection only when the socket serving it fails; a rotated-out socket ending changes nothing.
func (b *binanceLiveStreamConnection) reportSocketEnded(socket *binanceLiveStreamSocket) {
	b.mutex.Lock()
	isServing := b.current == socket
	b.mutex.Unlock()

	if isServing {
		b.end()
	}
}

// end closes every follow on the connection so the domain reports them stalled and re-follows through a fresh connection.
func (b *binanceLiveStreamConnection) end() {
	b.endOnce.Do(func() {
		b.mutex.Lock()
		close(b.ended)
		if b.idleTimer != nil {
			b.idleTimer.Stop()
		}
		b.rotationTimer.Stop()
		subscribers := []*binanceLiveStreamSubscriber{}
		for _, subscription := range b.streams {
			for subscriber := range subscription.subscribers {
				subscribers = append(subscribers, subscriber)
			}
		}
		socket := b.current
		b.mutex.Unlock()

		b.cancel()
		socket.close()
		for _, subscriber := range subscribers {
			subscriber.end()
		}
	})
}

// rotate moves every stream to a new socket before the venue's daily cut, make-before-break: the old socket keeps serving until the replacement has acknowledged every stream, so no follow ends. A failed attempt keeps the old socket and is retried.
func (b *binanceLiveStreamConnection) rotate() {
	if b.isEnded() {
		return
	}

	dialContext, cancel := context.WithTimeout(b.connectionContext, subscribeAckTimeout)
	defer cancel()
	replacement, dialError := b.dial(dialContext)
	if dialError != nil {
		b.retryRotation(dialError)

		return
	}

	b.mutex.Lock()
	rotatedStreams := make([]string, 0, len(b.streams))
	for streamName := range b.streams {
		rotatedStreams = append(rotatedStreams, streamName)
	}
	sort.Strings(rotatedStreams)
	answer := make(chan error, 1)
	if len(rotatedStreams) == 0 {
		answer <- nil
	} else {
		b.rotationRequestId = b.nextRequestId.Add(1)
		b.rotationAnswer = answer
		replacement.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: rotatedStreams, Id: b.rotationRequestId,
		})
	}
	b.mutex.Unlock()
	b.start(replacement)

	answerTimer := time.NewTimer(subscribeAckTimeout)
	defer answerTimer.Stop()
	rotationError := error(nil)
	select {
	case rotationError = <-answer:
	case <-replacement.ended:
		rotationError = errors.New("the replacement connection ended before answering")
	case <-b.ended:
		rotationError = errBinanceLiveConnectionEnded
	case <-answerTimer.C:
		rotationError = fmt.Errorf("the source did not answer the replacement subscription within %s",
			subscribeAckTimeout)
	}

	b.mutex.Lock()
	b.rotationAnswer = nil
	if rotationError == nil && b.isEnded() {
		rotationError = errBinanceLiveConnectionEnded
	}
	if rotationError != nil {
		b.mutex.Unlock()
		replacement.close()
		b.retryRotation(rotationError)

		return
	}

	// Streams added or dropped while the replacement was being answered are caught up on it; one still waiting for its first answer is asked again there, since the old socket is about to go.
	isRotated := map[string]bool{}
	for _, streamName := range rotatedStreams {
		isRotated[streamName] = true
	}
	// Fire-and-forget requests still unanswered went out on the old socket, whose replies will never be read.
	for requestId, subscription := range b.pendingReplies {
		if subscription == nil {
			delete(b.pendingReplies, requestId)
		}
	}
	for streamName, subscription := range b.streams {
		if subscription.isAnswered && isRotated[streamName] {
			continue
		}
		requestId := b.nextRequestId.Add(1)
		if subscription.isAnswered {
			b.pendingReplies[requestId] = nil
		} else {
			delete(b.pendingReplies, subscription.requestId)
			subscription.requestId = requestId
			b.pendingReplies[requestId] = subscription
		}
		replacement.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: []string{streamName}, Id: requestId,
		})
	}
	for _, streamName := range rotatedStreams {
		if _, isFollowed := b.streams[streamName]; isFollowed {
			continue
		}
		requestId := b.nextRequestId.Add(1)
		b.pendingReplies[requestId] = nil
		replacement.send(binanceStreamControlRequest{
			Method: "UNSUBSCRIBE", Params: []string{streamName}, Id: requestId,
		})
	}

	retired := b.current
	b.current = replacement
	b.rotationTimer.Reset(b.rotationAge)
	b.mutex.Unlock()

	retired.close()
}

// retryRotation keeps the old socket serving; at worst the venue cuts it at 24 hours, which ends its follows and the domain re-follows them.
func (b *binanceLiveStreamConnection) retryRotation(rotationError error) {
	if b.isEnded() {
		return
	}
	log.Printf("live market data: %s: rotating to a new connection failed, keeping the current one: %v",
		b.baseUrl, rotationError)
	b.rotationTimer.Reset(min(rotationRetryDelay, b.rotationAge))
}
