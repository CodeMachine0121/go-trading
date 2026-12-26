package marketdata

import (
	"context"
	"encoding/json"
	"log"
	"sync"

	"github.com/coder/websocket"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// binanceLiveStreamSocket is one physical websocket behind a logical connection; rotation swaps it, so frames it reads are tagged with its generation.
type binanceLiveStreamSocket struct {
	connection *websocket.Conn
	generation int64
	pacer      venuehttp.RequestPacer

	// socketContext is the socket's own, never a follow's: the websocket library closes the connection when a Read context is cancelled.
	socketContext context.Context
	cancel        context.CancelFunc
	closeOnce     sync.Once

	// The outbox keeps control requests in the order the registry changed, so an UNSUBSCRIBE can never overtake the SUBSCRIBE after it.
	outboxMutex  sync.Mutex
	outbox       []binanceStreamControlRequest
	outboxSignal chan struct{}

	// ended closes when the reader stops, whatever the reason.
	ended chan struct{}
}

// send queues a control request and returns at once, so it is safe to call while the connection's mutex is held.
func (socket *binanceLiveStreamSocket) send(request binanceStreamControlRequest) {
	socket.outboxMutex.Lock()
	socket.outbox = append(socket.outbox, request)
	socket.outboxMutex.Unlock()

	select {
	case socket.outboxSignal <- struct{}{}:
	default:
	}
}

// write drains the outbox in order, paced under the venue's per-connection message limit; a failed write ends the socket.
func (socket *binanceLiveStreamSocket) write() {
	for {
		select {
		case <-socket.socketContext.Done():
			return
		case <-socket.outboxSignal:
		}

		socket.outboxMutex.Lock()
		requests := socket.outbox
		socket.outbox = nil
		socket.outboxMutex.Unlock()

		for _, request := range requests {
			if turnError := socket.pacer.WaitForTurn(socket.socketContext); turnError != nil {
				return
			}

			body, encodeError := json.Marshal(request)
			if encodeError != nil {
				log.Printf("live market data: cannot encode %s request: %v", request.Method, encodeError)
				socket.close()

				return
			}

			if writeError := socket.connection.Write(
				socket.socketContext, websocket.MessageText, body,
			); writeError != nil {
				if socket.socketContext.Err() == nil {
					log.Printf("live market data: cannot send %s request: %v", request.Method, writeError)
				}
				socket.close()

				return
			}
		}
	}
}

// read hands every frame to its connection until the socket fails or a frame cannot be understood; one bad frame ends the socket rather than passing on half a candle.
func (socket *binanceLiveStreamSocket) read(owner *binanceLiveStreamConnection) {
	defer owner.reportSocketEnded(socket)
	defer close(socket.ended)
	defer socket.close()

	for {
		_, body, readError := socket.connection.Read(socket.socketContext)
		if readError != nil {
			// Do not log an intentional shutdown.
			if socket.socketContext.Err() == nil {
				log.Printf("live market data: the feed from %s ended: %v", owner.baseUrl, readError)
			}

			return
		}

		var message binanceLiveStreamMessage
		if decodeError := json.Unmarshal(body, &message); decodeError != nil {
			log.Printf("live market data: unreadable message from %s: %v",
				owner.baseUrl, wiretypename.Keep(decodeError, wiretypename.MarketData))

			return
		}

		if message.Id != nil {
			owner.reportReply(message)

			continue
		}

		if message.EventType != "kline" {
			continue
		}

		liveKCandle, conversionError := message.KLine.toLiveKCandleVo()
		if conversionError != nil {
			log.Printf("live market data: %s: %v", owner.baseUrl, conversionError)

			return
		}

		owner.reportKLine(liveKCandle, message.streamName(), socket.generation)
	}
}

// close is safe to call from any goroutine, any number of times; the close error is ignored since the peer is usually already gone.
func (socket *binanceLiveStreamSocket) close() {
	socket.closeOnce.Do(func() {
		socket.cancel()
		_ = socket.connection.CloseNow()
	})
}
