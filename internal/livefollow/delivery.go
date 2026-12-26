package livefollow

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// Deps is what the live follow feature needs of the rest of the program.
type Deps struct {
	LiveMarketData         ILiveMarketDataProxy
	KCandles               IKCandleSaver
	TradingSymbols         ITradingSymbolReader
	Snapshots              ILiveKCandleSnapshotRepository
	ContractLiveMarketData ILiveMarketDataProxy
	ContractTradingSymbols IContractTradingSymbolReader

	Now     func() time.Time
	Markets market.MarketCatalogDomain

	UpdateIntervalCeiling time.Duration
	QuietTimeout          time.Duration
	MaximumRetryDelay     time.Duration
	RelayInterval         time.Duration

	RequiresSignIn gin.HandlerFunc
	// LiveStream limits how many live streams may be open at once.
	LiveStream gin.HandlerFunc
}

// Feature is what the live follow feature offers to the others: a job keeps the spot roster going, and the shutdown
// stops both.
type Feature struct {
	Spot     *KCandleFollowApplication
	Contract *KCandleContractFollowApplication
}

// Register builds the feature once and registers its routes. Live follow only shortens the wait for viewers; the
// scheduled round still stores every closed candle.
func Register(router gin.IRouter, deps Deps) Feature {
	feature := Feature{
		// Off duty, a roster is followed from what the replica on duty saw.
		Spot: NewKCandleFollowApplication(NewKCandleFollowService(deps.LiveMarketData, deps.KCandles, deps.TradingSymbols,
			deps.Now, deps.Markets, deps.UpdateIntervalCeiling, deps.QuietTimeout, deps.MaximumRetryDelay,
			deps.Snapshots, deps.RelayInterval)),
		// Nothing is stored here, because a contract candle needs four readings that only the ingestion round collects.
		Contract: NewKCandleContractFollowApplication(NewKCandleContractFollowService(deps.ContractLiveMarketData,
			deps.ContractTradingSymbols, deps.Now, deps.UpdateIntervalCeiling, deps.QuietTimeout, deps.MaximumRetryDelay)),
	}

	kCandleFollowHandler := NewKCandleFollowHandler(feature.Spot, feature.Contract)
	router.GET("/k-candles/live", deps.RequiresSignIn, deps.LiveStream, kCandleFollowHandler.WatchKCandles)
	router.GET("/contract-k-candles/live", deps.RequiresSignIn, deps.LiveStream,
		kCandleFollowHandler.WatchKCandleContracts)

	return feature
}

// Stop ends every live follow, each of which holds a request open.
func (feature Feature) Stop() {
	feature.Spot.Stop()
	feature.Contract.Stop()
}

// defaultSseHeartbeatInterval keeps a quiet stream under Cloudflare's ~100 s idle cut-off with room for three misses.
const defaultSseHeartbeatInterval = 25 * time.Second

var (
	sseDataPrefix = []byte("data: ")
	sseEventEnd   = []byte("\n\n")
	// ssePingFrame is an SSE comment, which EventSource and every data-line reader skip.
	ssePingFrame = []byte(": ping\n\n")
)

// KCandleFollowHandler streams live spot and contract K candle updates as server-sent events, only translating what the application hands it.
type KCandleFollowHandler struct {
	kCandleFollowApplication         *KCandleFollowApplication
	kCandleContractFollowApplication *KCandleContractFollowApplication
	heartbeatInterval                time.Duration
}

// KCandleFollowControllerOption adjusts the controller; only tests need one.
type KCandleFollowControllerOption func(*KCandleFollowHandler)

// WithHeartbeatInterval sets how long a stream may stay silent before a ping; zero or less keeps the default.
func WithHeartbeatInterval(heartbeatInterval time.Duration) KCandleFollowControllerOption {
	return func(kCandleFollowHandler *KCandleFollowHandler) {
		if heartbeatInterval > 0 {
			kCandleFollowHandler.heartbeatInterval = heartbeatInterval
		}
	}
}

func NewKCandleFollowHandler(
	kCandleFollowApplication *KCandleFollowApplication,
	kCandleContractFollowApplication *KCandleContractFollowApplication,
	options ...KCandleFollowControllerOption,
) *KCandleFollowHandler {
	kCandleFollowHandler := &KCandleFollowHandler{
		kCandleFollowApplication:         kCandleFollowApplication,
		kCandleContractFollowApplication: kCandleContractFollowApplication,
		heartbeatInterval:                defaultSseHeartbeatInterval,
	}
	for _, option := range options {
		option(kCandleFollowHandler)
	}

	return kCandleFollowHandler
}

// WatchKCandles handles GET /k-candles/live?symbol=BTCUSDT.
func (kCandleFollowHandler *KCandleFollowHandler) WatchKCandles(ginContext *gin.Context) {
	symbol := ginContext.Query("symbol")
	if symbol == "" {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定交易標的"})

		return
	}

	updates, watchError := kCandleFollowHandler.kCandleFollowApplication.
		WatchKCandles(ginContext.Request.Context(), symbol)

	kCandleFollowHandler.stream(ginContext, updates, watchError)
}

// WatchKCandleContracts handles GET /contract-k-candles/live?symbol=BTCUSDT, never following the spot market of the same code.
func (kCandleFollowHandler *KCandleFollowHandler) WatchKCandleContracts(ginContext *gin.Context) {
	symbol := ginContext.Query("symbol")
	if symbol == "" {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": "請指定合約標的"})

		return
	}

	updates, watchError := kCandleFollowHandler.kCandleContractFollowApplication.
		WatchKCandleContracts(ginContext.Request.Context(), symbol)

	kCandleFollowHandler.stream(ginContext, updates, watchError)
}

// stream answers a refused follow with the matching status, otherwise writes each update as an SSE event, and a ping comment whenever the stream has been silent for a heartbeat interval, until the updates or the request end.
func (kCandleFollowHandler *KCandleFollowHandler) stream(
	ginContext *gin.Context, updates <-chan KCandleFollowUpdateDto, watchError error,
) {
	if watchError != nil {
		// An unknown market is the caller's to fix and must not read like a system shutting down.
		switch {
		case errors.Is(watchError, tradingsymbol.ErrTradingSymbolNotRegistered):
			ginContext.JSON(http.StatusNotFound, gin.H{"message": watchError.Error()})
		case errors.Is(watchError, contractkcandle.ErrKCandleContractValidation):
			ginContext.JSON(http.StatusBadRequest, gin.H{"message": watchError.Error()})
		case errors.Is(watchError, ErrContractTradingSymbolNotWatched):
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
	heartbeat := time.NewTicker(kCandleFollowHandler.heartbeatInterval)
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
			heartbeat.Reset(kCandleFollowHandler.heartbeatInterval)
		}
	}
}
