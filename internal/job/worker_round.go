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
func (w *workerRound) Start(executionContext context.Context) {
	w.repeatingRound.Start(executionContext)

	go func() {
		<-w.repeatingRound.Finished()
		w.letGo()
		close(w.finished)
	}()
}

func (w *workerRound) Finished() <-chan struct{} {
	return w.finished
}
