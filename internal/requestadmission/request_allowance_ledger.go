package requestadmission

import (
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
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

// RequestAllowanceLedger keeps one refilling allowance per requester across 64 shards and progressively forgets those that have refilled,
// which is lossless because a full allowance behaves exactly like a fresh one.
type RequestAllowanceLedger struct {
	refillRate  rate.Limit
	burst       int
	shards      [allowanceShardCount]allowanceShard
	sweepCursor atomic.Uint32
}

// NewRequestAllowanceLedger raises a zero or negative budget to one per minute, saving up one.
func NewRequestAllowanceLedger(budget RequestBudgetVo) *RequestAllowanceLedger {
	requestsPerMinute := max(1, budget.RequestsPerMinute)
	burst := max(1, budget.Burst)

	ledger := &RequestAllowanceLedger{
		refillRate: rate.Every(time.Minute / time.Duration(requestsPerMinute)),
		burst:      burst,
	}
	for index := range ledger.shards {
		ledger.shards[index].entries = make(map[string]*allowanceEntry)
	}

	return ledger
}

// Admit spends one allowance, or refuses with the wait until the next one without spending anything.
func (r *RequestAllowanceLedger) Admit(requesterKey string, now time.Time) error {
	// FNV-1a 64-bit hash inline to avoid heap allocations on the hot request path.
	hash := uint64(14695981039346656037)
	for index := range len(requesterKey) {
		hash ^= uint64(requesterKey[index])
		hash *= 1099511628211
	}
	shardIndex := uint32(hash & (allowanceShardCount - 1))

	admitError := r.shards[shardIndex].admit(requesterKey, now, r.refillRate, r.burst)

	// Opportunistically sweep one peer shard after releasing the target shard lock so two shard locks are never held together.
	peerIndex := (r.sweepCursor.Add(1) - 1) & (allowanceShardCount - 1)
	if peerIndex == shardIndex {
		peerIndex = (peerIndex + 1) & (allowanceShardCount - 1)
	}
	r.shards[peerIndex].trySweep(now, float64(r.burst))

	return admitError
}

func (r *RequestAllowanceLedger) TrackedRequesterCount() int {
	total := 0
	for index := range r.shards {
		total += r.shards[index].count()
	}

	return total
}

// admit scopes the target shard mutex to updating the entry, reserving a token, and sweeping refilled peers before unlocking via defer.
func (a *allowanceShard) admit(
	requesterKey string, now time.Time, refillRate rate.Limit, burst int,
) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	entry, isKnown := a.entries[requesterKey]
	if isKnown {
		a.unlink(entry)
	} else {
		entry = &allowanceEntry{
			key:     requesterKey,
			limiter: rate.NewLimiter(refillRate, burst),
		}
		a.entries[requesterKey] = entry
	}
	entry.older = a.newest
	entry.newer = nil
	if a.newest != nil {
		a.newest.newer = entry
	} else {
		a.oldest = entry
	}
	a.newest = entry

	reservation := entry.limiter.ReserveN(now, 1)
	admitError := error(nil)
	if delay := reservation.DelayFrom(now); delay > 0 {
		reservation.CancelAt(now)
		admitError = RequestRateExceededError{RetryAfter: delay}
	}

	a.sweepRefilled(now, float64(burst), entry)

	return admitError
}

// trySweep scopes the non-blocking TryLock to opportunistic peer cleanup so busy shards are never stalled and locks always release via defer.
func (a *allowanceShard) trySweep(now time.Time, burst float64) {
	if !a.mutex.TryLock() {
		return
	}
	defer a.mutex.Unlock()

	a.sweepRefilled(now, burst, nil)
}

// count scopes the shard mutex to reading its tracked count so TrackedRequesterCount never holds more than one shard lock at once.
func (a *allowanceShard) count() int {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	return len(a.entries)
}

func (a *allowanceShard) sweepRefilled(now time.Time, burst float64, skip *allowanceEntry) {
	inspectBudget := min(len(a.entries), maxEvictionsPerAdmit)
	for range inspectBudget {
		cursor := a.sweepCursor
		if cursor == nil {
			cursor = a.oldest
		}
		if cursor == nil {
			return
		}
		next := cursor.newer
		if cursor != skip && cursor.limiter.TokensAt(now) >= burst {
			a.unlink(cursor)
			delete(a.entries, cursor.key)
			a.sweepCursor = next
			continue
		}
		a.sweepCursor = next
	}
}

func (a *allowanceShard) unlink(entry *allowanceEntry) {
	if a.sweepCursor == entry {
		a.sweepCursor = entry.newer
	}
	if entry.older != nil {
		entry.older.newer = entry.newer
	} else {
		a.oldest = entry.newer
	}
	if entry.newer != nil {
		entry.newer.older = entry.older
	} else {
		a.newest = entry.older
	}
	entry.older = nil
	entry.newer = nil
}
