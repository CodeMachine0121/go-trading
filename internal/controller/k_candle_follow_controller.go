package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// defaultSseHeartbeatInterval keeps a quiet stream under Cloudflare's ~100 s idle cut-off with room for three misses.
const defaultSseHeartbeatInterval = 25 * time.Second

var (
	sseDataPrefix = []byte("data: ")
	sseEventEnd   = []byte("\n\n")
	// ssePingFrame is an SSE comment, which EventSource and every data-line reader skip.
	ssePingFrame = []byte(": ping\n\n")
)

// KCandleFollowController streams live spot and contract K candle updates as server-sent events, only translating what the application hands it.
type KCandleFollowController struct {
	kCandleFollowApplication         *application.KCandleFollowApplication
	kCandleContractFollowApplication *application.KCandleContractFollowApplication
	heartbeatInterval                time.Duration
}

// KCandleFollowControllerOption adjusts the controller; only tests need one.
type KCandleFollowControllerOption func(*KCandleFollowController)

// WithHeartbeatInterval sets how long a stream may stay silent before a ping; zero or less keeps the default.
func WithHeartbeatInterval(heartbeatInterval time.Duration) KCandleFollowControllerOption {
	return func(kCandleFollowController *KCandleFollowController) {
		if heartbeatInterval > 0 {
			kCandleFollowController.heartbeatInterval = heartbeatInterval
		}
	}
}

func NewKCandleFollowController(
	kCandleFollowApplication *application.KCandleFollowApplication,
	kCandleContractFollowApplication *application.KCandleContractFollowApplication,
	options ...KCandleFollowControllerOption,
) *KCandleFollowController {
	kCandleFollowController := &KCandleFollowController{
		kCandleFollowApplication:         kCandleFollowApplication,
		kCandleContractFollowApplication: kCandleContractFollowApplication,
		heartbeatInterval:                defaultSseHeartbeatInterval,
	}
	for _, option := range options {
		option(kCandleFollowController)
	}

	return kCandleFollowController
}

// WatchKCandles handles GET /k-candles/live?symbol=BTCUSDT.
func (kCandleFollowController *KCandleFollowController) WatchKCandles(ginContext *gin.Context) {
	symbol := ginContext.Query("symbol")
	if symbol == "" {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的"})

		return
	}

	updates, watchError := kCandleFollowController.kCandleFollowApplication.
		WatchKCandles(ginContext.Request.Context(), symbol)

	kCandleFollowController.stream(ginContext, updates, watchError)
}

// WatchKCandleContracts handles GET /contract-k-candles/live?symbol=BTCUSDT, never following the spot market of the same code.
func (kCandleFollowController *KCandleFollowController) WatchKCandleContracts(ginContext *gin.Context) {
	symbol := ginContext.Query("symbol")
	if symbol == "" {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定合約標的"})

		return
	}

	updates, watchError := kCandleFollowController.kCandleContractFollowApplication.
		WatchKCandleContracts(ginContext.Request.Context(), symbol)

	kCandleFollowController.stream(ginContext, updates, watchError)
}

// stream answers a refused follow with the matching status, otherwise writes each update as an SSE event, and a ping comment whenever the stream has been silent for a heartbeat interval, until the updates or the request end.
func (kCandleFollowController *KCandleFollowController) stream(
	ginContext *gin.Context, updates <-chan dto.KCandleFollowUpdateDto, watchError error,
) {
	if watchError != nil {
		// An unknown market is the caller's to fix and must not read like a system shutting down.
		switch {
		case errors.Is(watchError, tradingsymbol.ErrTradingSymbolNotRegistered):
			ginContext.JSON(http.StatusNotFound, gin.H{"message": watchError.Error()})
		case errors.Is(watchError, contractkcandle.ErrKCandleContractValidation):
			ginContext.JSON(http.StatusBadRequest, gin.H{"message": watchError.Error()})
		case errors.Is(watchError, domains.ErrContractTradingSymbolNotWatched):
			ginContext.JSON(http.StatusConflict, gin.H{"message": watchError.Error()})
		default:
			ginContext.JSON(http.StatusServiceUnavailable, gin.H{"message": watchError.Error()})
		}

		return
	}

	ginContext.Header("Content-Type", "text/event-stream")
	ginContext.Header("Cache-Control", "no-cache")
	ginContext.Header("Connection", "keep-alive")
	// Stops buffering proxies from holding updates until the connection ends.
	ginContext.Header("X-Accel-Buffering", "no")

	// Written by hand because gin's streaming helper relies on the deprecated CloseNotify; the request context covers every way a request ends.
	requestEnded := ginContext.Request.Context().Done()
	// Every write, event or ping, stays on this goroutine; a ping is sent only after a full interval of silence.
	heartbeat := time.NewTicker(kCandleFollowController.heartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-requestEnded:
			return

		case <-heartbeat.C:
			if _, writeError := ginContext.Writer.Write(ssePingFrame); writeError != nil {
				return
			}
			ginContext.Writer.Flush()

		case update, isDelivering := <-updates:
			if !isDelivering {
				return
			}

			// The publisher encoded the update once for every viewer; only updates built elsewhere still need encoding here.
			body := update.EncodedJson
			if len(body) == 0 {
				encoded, encodeError := json.Marshal(update)
				if encodeError != nil {
					return
				}
				body = encoded
			}

			if _, writeError := ginContext.Writer.Write(sseDataPrefix); writeError != nil {
				return
			}
			if _, writeError := ginContext.Writer.Write(body); writeError != nil {
				return
			}
			if _, writeError := ginContext.Writer.Write(sseEventEnd); writeError != nil {
				return
			}
			ginContext.Writer.Flush()
			heartbeat.Reset(kCandleFollowController.heartbeatInterval)
		}
	}
}
