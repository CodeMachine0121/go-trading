package marketdata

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
func (connection *binanceLiveStreamConnection) dial(
	dialContext context.Context,
) (*binanceLiveStreamSocket, error) {
	webSocket, _, dialError := websocket.Dial(dialContext, connection.baseUrl, nil) //nolint:bodyclose // the library documents that this response body never needs closing
	if dialError != nil {
		return nil, fmt.Errorf("follow k candles from %s: %w", connection.baseUrl, dialError)
	}

	socketContext, cancel := context.WithCancel(connection.connectionContext)

	return &binanceLiveStreamSocket{
		connection:    webSocket,
		generation:    connection.nextGeneration.Add(1),
		pacer:         venuehttp.NewRequestPacer(controlMessagesPerSecond * 60),
		socketContext: socketContext,
		cancel:        cancel,
		outboxSignal:  make(chan struct{}, 1),
		ended:         make(chan struct{}),
	}, nil
}

// start runs the socket's writer and reader; both stop when the socket or the connection ends.
func (connection *binanceLiveStreamConnection) start(socket *binanceLiveStreamSocket) {
	go socket.write()
	go socket.read(connection)
}

// streamCount lets the proxy keep each connection under its stream cap.
func (connection *binanceLiveStreamConnection) streamCount() int {
	connection.mutex.Lock()
	defer connection.mutex.Unlock()

	return len(connection.streams)
}

// isEnded never blocks, so the proxy can sweep ended connections under its own mutex.
func (connection *binanceLiveStreamConnection) isEnded() bool {
	select {
	case <-connection.ended:
		return true
	default:
		return false
	}
}

// subscribe returns a follow only once the venue has acknowledged its stream, so a channel handed to the domain is a channel that will carry candles; a refusal, a silent venue or a cancelled follow fails this follow alone.
func (connection *binanceLiveStreamConnection) subscribe(
	followContext context.Context, streamName string,
) (*binanceLiveStreamSubscriber, error) {
	connection.mutex.Lock()
	if connection.isEnded() {
		connection.mutex.Unlock()

		return nil, errBinanceLiveConnectionEnded
	}
	connection.idleRound++
	if connection.idleTimer != nil {
		connection.idleTimer.Stop()
	}

	subscription, isFollowed := connection.streams[streamName]
	if !isFollowed {
		subscription = &binanceLiveStreamSubscription{
			streamName:   streamName,
			subscribers:  map[*binanceLiveStreamSubscriber]struct{}{},
			acknowledged: make(chan struct{}),
		}
		connection.streams[streamName] = subscription
		subscription.requestId = connection.nextRequestId.Add(1)
		connection.pendingReplies[subscription.requestId] = subscription
		connection.current.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: []string{streamName}, Id: subscription.requestId,
		})
	}
	subscription.waiters++
	connection.mutex.Unlock()

	answerTimer := time.NewTimer(subscribeAckTimeout)
	defer answerTimer.Stop()

	waitError := error(nil)
	select {
	case <-subscription.acknowledged:
	case <-followContext.Done():
		waitError = fmt.Errorf("follow k candles %s: %w", streamName, followContext.Err())
	case <-connection.ended:
		waitError = errBinanceLiveConnectionEnded
	case <-answerTimer.C:
		waitError = fmt.Errorf("follow k candles %s: the source did not answer the subscription within %s",
			streamName, subscribeAckTimeout)
	}

	connection.mutex.Lock()
	defer connection.mutex.Unlock()

	subscription.waiters--
	// Checked under the mutex because end collects subscribers under it: joining after that would leave a channel nobody closes.
	if waitError == nil && connection.isEnded() {
		waitError = errBinanceLiveConnectionEnded
	}
	if waitError == nil && subscription.isRefused {
		waitError = subscription.refusal
	}
	if waitError != nil {
		if subscription.isUnused() {
			connection.remove(subscription)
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
		case <-connection.ended:
		}
		connection.unsubscribe(subscription, subscriber)
	}()

	return subscriber, nil
}

// unsubscribe drops one follow; the venue is told only when nobody else follows or waits for that stream.
func (connection *binanceLiveStreamConnection) unsubscribe(
	subscription *binanceLiveStreamSubscription, subscriber *binanceLiveStreamSubscriber,
) {
	connection.mutex.Lock()
	delete(subscription.subscribers, subscriber)
	if subscription.isUnused() {
		connection.remove(subscription)
	}
	connection.mutex.Unlock()

	subscriber.end()
}

// remove forgets a stream, unsubscribing it unless the venue refused it — also after a timeout, so a late yes cannot leave an orphan stream — and starts the idle grace once nothing is left. Callers hold the mutex.
func (connection *binanceLiveStreamConnection) remove(subscription *binanceLiveStreamSubscription) {
	// An ended connection has nothing to tell the venue and nothing to keep idle.
	if connection.isEnded() || connection.streams[subscription.streamName] != subscription {
		return
	}
	delete(connection.streams, subscription.streamName)
	delete(connection.pendingReplies, subscription.requestId)

	if !subscription.isRefused {
		requestId := connection.nextRequestId.Add(1)
		connection.pendingReplies[requestId] = nil
		connection.current.send(binanceStreamControlRequest{
			Method: "UNSUBSCRIBE", Params: []string{subscription.streamName}, Id: requestId,
		})
	}

	if len(connection.streams) > 0 {
		return
	}
	connection.idleRound++
	idleRound := connection.idleRound
	connection.idleTimer = time.AfterFunc(connection.idleGrace, func() {
		connection.mutex.Lock()
		isStillIdle := connection.idleRound == idleRound && len(connection.streams) == 0
		connection.mutex.Unlock()

		if isStillIdle {
			connection.end()
		}
	})
}

// reportReply resolves the request the venue answered; unknown ids, such as one already given up on, are ignored.
func (connection *binanceLiveStreamConnection) reportReply(message binanceLiveStreamMessage) {
	connection.mutex.Lock()
	defer connection.mutex.Unlock()

	if connection.rotationAnswer != nil && *message.Id == connection.rotationRequestId {
		connection.rotationAnswer <- message.refusal()
		connection.rotationAnswer = nil

		return
	}

	subscription, isPending := connection.pendingReplies[*message.Id]
	if !isPending {
		return
	}
	delete(connection.pendingReplies, *message.Id)

	refusal := message.refusal()
	if subscription == nil {
		if refusal != nil {
			log.Printf("live market data: %s: unsubscribe: %v", connection.baseUrl, refusal)
		}

		return
	}

	if refusal == nil {
		subscription.acknowledge()

		return
	}
	subscription.refuse(fmt.Errorf("follow k candles %s: %w", subscription.streamName, refusal))
	connection.remove(subscription)
}

// reportKLine fans a candle out to the stream's follows; a candle from a socket already rotated out is dropped, since its replacement carries the same stream. Delivery happens outside the mutex because a closed candle may wait for a slow follow.
func (connection *binanceLiveStreamConnection) reportKLine(
	liveKCandle livefollow.LiveKCandleVo, streamName string, generation int64,
) {
	connection.mutex.Lock()
	subscription, isFollowed := connection.streams[streamName]
	if !isFollowed || connection.isEnded() || generation != connection.current.generation {
		connection.mutex.Unlock()

		return
	}
	subscribers := make([]*binanceLiveStreamSubscriber, 0, len(subscription.subscribers))
	for subscriber := range subscription.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	connection.mutex.Unlock()

	for _, subscriber := range subscribers {
		subscriber.deliver(liveKCandle, connection.ended)
	}
}

// reportSocketEnded ends the connection only when the socket serving it fails; a rotated-out socket ending changes nothing.
func (connection *binanceLiveStreamConnection) reportSocketEnded(socket *binanceLiveStreamSocket) {
	connection.mutex.Lock()
	isServing := connection.current == socket
	connection.mutex.Unlock()

	if isServing {
		connection.end()
	}
}

// end closes every follow on the connection so the domain reports them stalled and re-follows through a fresh connection.
func (connection *binanceLiveStreamConnection) end() {
	connection.endOnce.Do(func() {
		connection.mutex.Lock()
		close(connection.ended)
		if connection.idleTimer != nil {
			connection.idleTimer.Stop()
		}
		connection.rotationTimer.Stop()
		subscribers := []*binanceLiveStreamSubscriber{}
		for _, subscription := range connection.streams {
			for subscriber := range subscription.subscribers {
				subscribers = append(subscribers, subscriber)
			}
		}
		socket := connection.current
		connection.mutex.Unlock()

		connection.cancel()
		socket.close()
		for _, subscriber := range subscribers {
			subscriber.end()
		}
	})
}

// rotate moves every stream to a new socket before the venue's daily cut, make-before-break: the old socket keeps serving until the replacement has acknowledged every stream, so no follow ends. A failed attempt keeps the old socket and is retried.
func (connection *binanceLiveStreamConnection) rotate() {
	if connection.isEnded() {
		return
	}

	dialContext, cancel := context.WithTimeout(connection.connectionContext, subscribeAckTimeout)
	defer cancel()
	replacement, dialError := connection.dial(dialContext)
	if dialError != nil {
		connection.retryRotation(dialError)

		return
	}

	connection.mutex.Lock()
	rotatedStreams := make([]string, 0, len(connection.streams))
	for streamName := range connection.streams {
		rotatedStreams = append(rotatedStreams, streamName)
	}
	sort.Strings(rotatedStreams)
	answer := make(chan error, 1)
	if len(rotatedStreams) == 0 {
		answer <- nil
	} else {
		connection.rotationRequestId = connection.nextRequestId.Add(1)
		connection.rotationAnswer = answer
		replacement.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: rotatedStreams, Id: connection.rotationRequestId,
		})
	}
	connection.mutex.Unlock()
	connection.start(replacement)

	answerTimer := time.NewTimer(subscribeAckTimeout)
	defer answerTimer.Stop()
	rotationError := error(nil)
	select {
	case rotationError = <-answer:
	case <-replacement.ended:
		rotationError = errors.New("the replacement connection ended before answering")
	case <-connection.ended:
		rotationError = errBinanceLiveConnectionEnded
	case <-answerTimer.C:
		rotationError = fmt.Errorf("the source did not answer the replacement subscription within %s",
			subscribeAckTimeout)
	}

	connection.mutex.Lock()
	connection.rotationAnswer = nil
	if rotationError == nil && connection.isEnded() {
		rotationError = errBinanceLiveConnectionEnded
	}
	if rotationError != nil {
		connection.mutex.Unlock()
		replacement.close()
		connection.retryRotation(rotationError)

		return
	}

	// Streams added or dropped while the replacement was being answered are caught up on it; one still waiting for its first answer is asked again there, since the old socket is about to go.
	isRotated := map[string]bool{}
	for _, streamName := range rotatedStreams {
		isRotated[streamName] = true
	}
	// Fire-and-forget requests still unanswered went out on the old socket, whose replies will never be read.
	for requestId, subscription := range connection.pendingReplies {
		if subscription == nil {
			delete(connection.pendingReplies, requestId)
		}
	}
	for streamName, subscription := range connection.streams {
		if subscription.isAnswered && isRotated[streamName] {
			continue
		}
		requestId := connection.nextRequestId.Add(1)
		if subscription.isAnswered {
			connection.pendingReplies[requestId] = nil
		} else {
			delete(connection.pendingReplies, subscription.requestId)
			subscription.requestId = requestId
			connection.pendingReplies[requestId] = subscription
		}
		replacement.send(binanceStreamControlRequest{
			Method: "SUBSCRIBE", Params: []string{streamName}, Id: requestId,
		})
	}
	for _, streamName := range rotatedStreams {
		if _, isFollowed := connection.streams[streamName]; isFollowed {
			continue
		}
		requestId := connection.nextRequestId.Add(1)
		connection.pendingReplies[requestId] = nil
		replacement.send(binanceStreamControlRequest{
			Method: "UNSUBSCRIBE", Params: []string{streamName}, Id: requestId,
		})
	}

	retired := connection.current
	connection.current = replacement
	connection.rotationTimer.Reset(connection.rotationAge)
	connection.mutex.Unlock()

	retired.close()
}

// retryRotation keeps the old socket serving; at worst the venue cuts it at 24 hours, which ends its follows and the domain re-follows them.
func (connection *binanceLiveStreamConnection) retryRotation(rotationError error) {
	if connection.isEnded() {
		return
	}
	log.Printf("live market data: %s: rotating to a new connection failed, keeping the current one: %v",
		connection.baseUrl, rotationError)
	connection.rotationTimer.Reset(min(rotationRetryDelay, connection.rotationAge))
}
