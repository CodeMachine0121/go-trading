package livefollow

import "context"

// kCandleFollowViewer is one viewer's seat on a follow. Ids restart at zero per follow, so an id means nothing without
// the follow it was given by.
type kCandleFollowViewer struct {
	follow  *kCandleFollowSymbol
	id      int
	updates <-chan KCandleFollowUpdateDto
}

// leaveWhenDone waits for the viewer's context to end and gives the seat up; the last to leave takes the line down.
func (viewer kCandleFollowViewer) leaveWhenDone(executionContext context.Context, registry *kCandleFollowRegistry) {
	<-executionContext.Done()

	if departingChannel, isLineLeft := registry.takeLineLeftBy(viewer); isLineLeft {
		departingChannel.cancel()
	}
}
