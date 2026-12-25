package domains

import (
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

const (
	// allowanceShardCount must stay a power of two so shard selection uses a bitmask.
	allowanceShardCount = 64
	// maxEvictionsPerAdmit bounds per-request cleanup work so every Admit stays O(1) even under high-cardinality traffic.
	maxEvictionsPerAdmit = 64
)

type allowanceEntry struct {
	key     string
	limiter *rate.Limiter
	older   *allowanceEntry
	newer   *allowanceEntry
}

type allowanceShard struct {
	mutex       sync.Mutex
	entries     map[string]*allowanceEntry
	oldest      *allowanceEntry
	newest      *allowanceEntry
	sweepCursor *allowanceEntry
}

// RequestAllowanceLedgerDomain keeps one refilling allowance per requester across 64 shards and progressively forgets those that have refilled,
// which is lossless because a full allowance behaves exactly like a fresh one.
type RequestAllowanceLedgerDomain struct {
	refillRate  rate.Limit
	burst       int
	shards      [allowanceShardCount]allowanceShard
	sweepCursor atomic.Uint32
}

// NewRequestAllowanceLedgerDomain raises a zero or negative budget to one per minute, saving up one.
func NewRequestAllowanceLedgerDomain(budget vo.RequestBudgetVo) *RequestAllowanceLedgerDomain {
	requestsPerMinute := max(1, budget.RequestsPerMinute)
	burst := max(1, budget.Burst)

	ledger := &RequestAllowanceLedgerDomain{
		refillRate: rate.Every(time.Minute / time.Duration(requestsPerMinute)),
		burst:      burst,
	}
	for index := range ledger.shards {
		ledger.shards[index].entries = make(map[string]*allowanceEntry)
	}

	return ledger
}

// Admit spends one allowance, or refuses with the wait until the next one without spending anything.
func (ledger *RequestAllowanceLedgerDomain) Admit(requesterKey string, now time.Time) error {
	// FNV-1a 64-bit hash inline to avoid heap allocations on the hot request path.
	hash := uint64(14695981039346656037)
	for index := range len(requesterKey) {
		hash ^= uint64(requesterKey[index])
		hash *= 1099511628211
	}
	shardIndex := uint32(hash & (allowanceShardCount - 1))

	admitError := ledger.shards[shardIndex].admit(requesterKey, now, ledger.refillRate, ledger.burst)

	// Opportunistically sweep one peer shard after releasing the target shard lock so two shard locks are never held together.
	peerIndex := (ledger.sweepCursor.Add(1) - 1) & (allowanceShardCount - 1)
	if peerIndex == shardIndex {
		peerIndex = (peerIndex + 1) & (allowanceShardCount - 1)
	}
	ledger.shards[peerIndex].trySweep(now, float64(ledger.burst))

	return admitError
}

func (ledger *RequestAllowanceLedgerDomain) TrackedRequesterCount() int {
	total := 0
	for index := range ledger.shards {
		total += ledger.shards[index].count()
	}

	return total
}

// admit scopes the target shard mutex to updating the entry, reserving a token, and sweeping refilled peers before unlocking via defer.
func (shard *allowanceShard) admit(
	requesterKey string, now time.Time, refillRate rate.Limit, burst int,
) error {
	shard.mutex.Lock()
	defer shard.mutex.Unlock()

	entry, isKnown := shard.entries[requesterKey]
	if isKnown {
		shard.unlink(entry)
	} else {
		entry = &allowanceEntry{
			key:     requesterKey,
			limiter: rate.NewLimiter(refillRate, burst),
		}
		shard.entries[requesterKey] = entry
	}
	entry.older = shard.newest
	entry.newer = nil
	if shard.newest != nil {
		shard.newest.newer = entry
	} else {
		shard.oldest = entry
	}
	shard.newest = entry

	reservation := entry.limiter.ReserveN(now, 1)
	admitError := error(nil)
	if delay := reservation.DelayFrom(now); delay > 0 {
		reservation.CancelAt(now)
		admitError = RequestRateExceededError{RetryAfter: delay}
	}

	shard.sweepRefilled(now, float64(burst), entry)

	return admitError
}

// trySweep scopes the non-blocking TryLock to opportunistic peer cleanup so busy shards are never stalled and locks always release via defer.
func (shard *allowanceShard) trySweep(now time.Time, burst float64) {
	if !shard.mutex.TryLock() {
		return
	}
	defer shard.mutex.Unlock()

	shard.sweepRefilled(now, burst, nil)
}

// count scopes the shard mutex to reading its tracked count so TrackedRequesterCount never holds more than one shard lock at once.
func (shard *allowanceShard) count() int {
	shard.mutex.Lock()
	defer shard.mutex.Unlock()

	return len(shard.entries)
}

func (shard *allowanceShard) sweepRefilled(now time.Time, burst float64, skip *allowanceEntry) {
	inspectBudget := min(len(shard.entries), maxEvictionsPerAdmit)
	for range inspectBudget {
		cursor := shard.sweepCursor
		if cursor == nil {
			cursor = shard.oldest
		}
		if cursor == nil {
			return
		}
		next := cursor.newer
		if cursor != skip && cursor.limiter.TokensAt(now) >= burst {
			shard.unlink(cursor)
			delete(shard.entries, cursor.key)
			shard.sweepCursor = next
			continue
		}
		shard.sweepCursor = next
	}
}

func (shard *allowanceShard) unlink(entry *allowanceEntry) {
	if shard.sweepCursor == entry {
		shard.sweepCursor = entry.newer
	}
	if entry.older != nil {
		entry.older.newer = entry.newer
	} else {
		shard.oldest = entry.newer
	}
	if entry.newer != nil {
		entry.newer.older = entry.older
	} else {
		shard.newest = entry.older
	}
	entry.older = nil
	entry.newer = nil
}
