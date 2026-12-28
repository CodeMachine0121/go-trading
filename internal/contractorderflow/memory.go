package contractorderflow

import (
	"context"
	"sync"
	"time"
)

// ContractOrderFlowMemory keeps recently gathered order flow days in this process only, least recently used dropped first once the budget is spent; it also lets one gatherer at a time work on a given day so the same archive is never downloaded twice at once.
// It holds no business rule: what a day holds and how it grows is ContractOrderFlowDayDomain's.
type ContractOrderFlowMemory struct {
	lock        sync.Mutex
	budgetBytes int64
	usedBytes   int64
	// useCount stamps each recall and keep, so the entry with the lowest stamp is the least recently used.
	useCount uint64
	entries  map[contractOrderFlowMemoryKey]*contractOrderFlowMemoryEntry
	// gatherers counts who holds or waits for each day's gathering lock, so idle locks are dropped.
	gatherers map[contractOrderFlowMemoryKey]*contractOrderFlowGatherer
}

// contractOrderFlowMemoryKey is the unit remembered: one symbol's day at one price step.
type contractOrderFlowMemoryKey struct {
	symbol    string
	dayStart  int64
	priceStep string
}

type contractOrderFlowMemoryEntry struct {
	day      ContractOrderFlowDayDomain
	bytes    int64
	lastUsed uint64
}

// contractOrderFlowGatherer's token is held by whoever gathers the day; a channel rather than a mutex so a waiter can give up when its own time runs out.
type contractOrderFlowGatherer struct {
	token   chan struct{}
	holders int
}

func NewContractOrderFlowMemory(budgetBytes int64) *ContractOrderFlowMemory {
	return &ContractOrderFlowMemory{
		budgetBytes: budgetBytes,
		entries:     map[contractOrderFlowMemoryKey]*contractOrderFlowMemoryEntry{},
		gatherers:   map[contractOrderFlowMemoryKey]*contractOrderFlowGatherer{},
	}
}

// Recall hands back what is remembered of that day, marking it recently used.
func (c *ContractOrderFlowMemory) Recall(
	symbol string, day time.Time, priceStep OrderFlowPriceStepDomain,
) (ContractOrderFlowDayDomain, bool) {
	c.lock.Lock()
	defer c.lock.Unlock()

	entry, isRemembered := c.entries[contractOrderFlowMemoryKey{
		symbol: symbol, dayStart: day.UTC().Unix(), priceStep: priceStep.Key()}]
	if !isRemembered {
		return ContractOrderFlowDayDomain{}, false
	}
	c.useCount++
	entry.lastUsed = c.useCount

	return entry.day, true
}

// Keep remembers the day in place of any earlier version of it, dropping the least recently used days until it fits; a day larger than the whole budget is not kept.
func (c *ContractOrderFlowMemory) Keep(symbol string, day ContractOrderFlowDayDomain) {
	key := contractOrderFlowMemoryKey{
		symbol: symbol, dayStart: day.DayStart().Unix(), priceStep: day.PriceStep().Key()}
	dayBytes := day.EstimatedBytes()

	c.lock.Lock()
	defer c.lock.Unlock()

	if entry, isRemembered := c.entries[key]; isRemembered {
		c.usedBytes -= entry.bytes
		delete(c.entries, key)
	}
	if dayBytes > c.budgetBytes {
		return
	}

	// Only a few hundred days are ever remembered, so finding the least recently used by a scan is cheap.
	for c.usedBytes+dayBytes > c.budgetBytes {
		oldestKey := contractOrderFlowMemoryKey{}
		oldestUse := ^uint64(0)
		for entryKey, entry := range c.entries {
			if entry.lastUsed < oldestUse {
				oldestKey, oldestUse = entryKey, entry.lastUsed
			}
		}
		c.usedBytes -= c.entries[oldestKey].bytes
		delete(c.entries, oldestKey)
	}

	c.useCount++
	c.entries[key] = &contractOrderFlowMemoryEntry{day: day, bytes: dayBytes, lastUsed: c.useCount}
	c.usedBytes += dayBytes
}

// Gathering waits until no one else gathers that day, or until the caller's own time runs out, and returns the release; hold it from the recall that found the day missing to the keep that fills it.
func (c *ContractOrderFlowMemory) Gathering(
	executionContext context.Context, symbol string, day time.Time, priceStep OrderFlowPriceStepDomain,
) (func(), error) {
	key := contractOrderFlowMemoryKey{symbol: symbol, dayStart: day.UTC().Unix(), priceStep: priceStep.Key()}

	c.lock.Lock()
	gatherer, isGathered := c.gatherers[key]
	if !isGathered {
		gatherer = &contractOrderFlowGatherer{token: make(chan struct{}, 1)}
		c.gatherers[key] = gatherer
	}
	gatherer.holders++
	c.lock.Unlock()

	leaving := func() {
		c.lock.Lock()
		defer c.lock.Unlock()
		gatherer.holders--
		if gatherer.holders == 0 {
			delete(c.gatherers, key)
		}
	}

	select {
	case gatherer.token <- struct{}{}:
	case <-executionContext.Done():
		leaving()

		return nil, executionContext.Err()
	}

	return func() {
		<-gatherer.token
		leaving()
	}, nil
}
