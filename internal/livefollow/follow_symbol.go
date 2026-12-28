package livefollow

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// viewerBufferSize is how far a viewer may fall behind before updates are dropped, so a slow viewer cannot stall the others; only forming candles are lost, as closed ones are already stored.
const viewerBufferSize = 8

// kCandleFollowSymbol is one followed market and its viewers, with its own lock so publishing to one market never blocks opening another; latestUpdate lets late arrivals see the current candle at once.
type kCandleFollowSymbol struct {
	symbol string
	market market.MarketVo
	// isOnARoster marks a follow kept for a roster place rather than a viewer, so it outlives its last viewer.
	isOnARoster bool
	// throttle is per symbol, not per channel, so a busy neighbour on the same line cannot slow this chart.
	throttle *ViewerUpdateThrottleDomain

	mutex        sync.Mutex
	viewers      map[int]chan KCandleFollowUpdateDto
	nextViewerId int
	latestUpdate KCandleFollowUpdateDto
	hasLatest    bool
	isStalled    bool
}

func newKCandleFollowSymbol(
	symbol string,
	market market.MarketVo,
	isOnARoster bool,
	throttle *ViewerUpdateThrottleDomain,
) *kCandleFollowSymbol {
	return &kCandleFollowSymbol{
		symbol:      symbol,
		market:      market,
		isOnARoster: isOnARoster,
		throttle:    throttle,
		viewers:     make(map[int]chan KCandleFollowUpdateDto),
	}
}

// join adds a viewer and, under the same lock, catches them up so no update can be missed in between.
func (k *kCandleFollowSymbol) join() kCandleFollowViewer {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	viewerId := k.nextViewerId
	k.nextViewerId++
	updates := make(chan KCandleFollowUpdateDto, viewerBufferSize)
	k.viewers[viewerId] = updates

	if k.hasLatest {
		updates <- k.latestUpdate
	}

	// Arriving during an outage must not look like a quiet market showing the last candle.
	if k.isStalled {
		updates <- k.stalledUpdate()
	}

	return kCandleFollowViewer{follow: k, id: viewerId, updates: updates}
}

// leave removes a viewer and reports whether that ends the follow; rostered follows never end this way.
func (k *kCandleFollowSymbol) leave(viewerId int) bool {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	updates, isViewing := k.viewers[viewerId]
	if !isViewing {
		return false
	}
	delete(k.viewers, viewerId)
	close(updates)

	return len(k.viewers) == 0 && !k.isOnARoster
}

// publish sends the update to every viewer, dropping it for ones whose buffer is full, and remembers candle-carrying updates for the next arrival.
// It encodes the update once, outside the lock, so viewers share the bytes instead of each encoding the same update.
func (k *kCandleFollowSymbol) publish(update KCandleFollowUpdateDto) {
	// A failed encoding leaves EncodedJson empty and the viewer's writer encodes it instead.
	if len(update.EncodedJson) == 0 {
		if encoded, encodeError := json.Marshal(update); encodeError == nil {
			update.EncodedJson = encoded
		}
	}

	k.mutex.Lock()
	defer k.mutex.Unlock()

	// Stalled carries no candle, so it is remembered as a state rather than as the latest shape.
	k.isStalled = update.Status == KCandleFollowStatusStalled
	// Listing the states that do carry a candle makes any future state default to carrying none.
	carriesACandle := update.Status == KCandleFollowStatusForming ||
		update.Status == KCandleFollowStatusClosed
	if carriesACandle {
		k.latestUpdate = update
		k.hasLatest = true
	}

	for _, updates := range k.viewers {
		select {
		case updates <- update:
		default:
		}
	}
}

// pass publishes the candle if the throttle admits it (closed candles always are) and reports whether it did.
func (k *kCandleFollowSymbol) pass(liveKCandle LiveKCandleVo, now time.Time) bool {
	if !k.throttle.Admit(liveKCandle, now) {
		return false
	}

	status := KCandleFollowStatusForming
	if liveKCandle.Closed {
		status = KCandleFollowStatusClosed
	}

	k.publish(KCandleFollowUpdateDto{
		Symbol:  liveKCandle.Symbol,
		Status:  status,
		KCandle: liveKCandle.ToDto(),
	})

	return true
}

// publishStalled tells viewers live updating stopped, whatever the cause.
func (k *kCandleFollowSymbol) publishStalled() {
	k.publish(k.stalledUpdate())
}

func (k *kCandleFollowSymbol) stalledUpdate() KCandleFollowUpdateDto {
	return KCandleFollowUpdateDto{
		Symbol: k.symbol,
		Status: KCandleFollowStatusStalled,
	}
}

// publishWithoutPlace tells viewers why the symbol lost its live place, before the follow ends and closes their channels without a reason.
func (k *kCandleFollowSymbol) publishWithoutPlace(status string) {
	k.publish(KCandleFollowUpdateDto{Symbol: k.symbol, Status: status})
}

// end closes every viewer's updates; the channel has already stopped publishing into them.
func (k *kCandleFollowSymbol) end() {
	k.mutex.Lock()
	defer k.mutex.Unlock()

	for viewerId, updates := range k.viewers {
		delete(k.viewers, viewerId)
		close(updates)
	}
}
