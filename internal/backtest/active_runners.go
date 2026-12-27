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

func (runners *activeRunners) Add(backtestRunID uint, runner *backtestRunner) {
	runners.mutex.Lock()
	defer runners.mutex.Unlock()

	runners.count++
	runners.ended.Add(1)
	runners.byRunID[backtestRunID] = runner
}

// End is called once for each Add, when nothing of the run is left to do.
func (runners *activeRunners) End(backtestRunID uint) {
	runners.mutex.Lock()
	defer runners.mutex.Unlock()

	delete(runners.byRunID, backtestRunID)
	runners.count--
	runners.ended.Done()
}

func (runners *activeRunners) ByRunID(backtestRunID uint) (*backtestRunner, bool) {
	runners.mutex.Lock()
	defer runners.mutex.Unlock()

	runner, isRunningHere := runners.byRunID[backtestRunID]

	return runner, isRunningHere
}

func (runners *activeRunners) Count() int {
	runners.mutex.Lock()
	defer runners.mutex.Unlock()

	return runners.count
}

// List is a copy, so its runners can be told to stop while others end.
func (runners *activeRunners) List() []*backtestRunner {
	runners.mutex.Lock()
	defer runners.mutex.Unlock()

	return slices.Collect(maps.Values(runners.byRunID))
}

// WaitUntilEnded must not race an Add.
func (runners *activeRunners) WaitUntilEnded() {
	runners.ended.Wait()
}
