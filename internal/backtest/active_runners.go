package backtest

import (
	"maps"
	"slices"
	"sync"
)

// activeRunners is every run this replica is replaying right now.
type activeRunners struct {
	mutex   sync.Mutex
	byRunID map[uint]*backtestRunner
	// count is kept beside the map, so it holds one for every Add even when a run is added twice.
	count int
	ended sync.WaitGroup
}

func newActiveRunners() *activeRunners {
	return &activeRunners{byRunID: map[uint]*backtestRunner{}}
}

func (a *activeRunners) Add(backtestRunID uint, runner *backtestRunner) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	a.count++
	a.ended.Add(1)
	a.byRunID[backtestRunID] = runner
}

// End is called once for each Add, when nothing of the run is left to do.
func (a *activeRunners) End(backtestRunID uint) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	delete(a.byRunID, backtestRunID)
	a.count--
	a.ended.Done()
}

func (a *activeRunners) ByRunID(backtestRunID uint) (*backtestRunner, bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	runner, isRunningHere := a.byRunID[backtestRunID]

	return runner, isRunningHere
}

func (a *activeRunners) Count() int {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	return a.count
}

// List is a copy, so its runners can be told to stop while others end.
func (a *activeRunners) List() []*backtestRunner {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	return slices.Collect(maps.Values(a.byRunID))
}

// WaitUntilEnded must not race an Add.
func (a *activeRunners) WaitUntilEnded() {
	a.ended.Wait()
}
