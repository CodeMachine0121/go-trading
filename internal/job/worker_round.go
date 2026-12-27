package job

import (
	"context"
)

// workerRound is a repeating round that starts work outliving the round; it has finished only once that work is let go of.
type workerRound struct {
	*repeatingRound
	// letGo cuts the work in flight off and returns once it has ended.
	letGo    func()
	finished chan struct{}
}

func newWorkerRound(repeatingRound *repeatingRound, letGo func()) *workerRound {
	return &workerRound{repeatingRound: repeatingRound, letGo: letGo, finished: make(chan struct{})}
}

// Start lets go of the work only after the rounds have ended, so none is started after the cut.
func (workerRound *workerRound) Start(executionContext context.Context) {
	workerRound.repeatingRound.Start(executionContext)

	go func() {
		<-workerRound.repeatingRound.Finished()
		workerRound.letGo()
		close(workerRound.finished)
	}()
}

func (workerRound *workerRound) Finished() <-chan struct{} {
	return workerRound.finished
}
