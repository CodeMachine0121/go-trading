package binance

// binanceLiveStreamSubscription is one stream on a connection and everyone following it; its fields are only touched
// under the owning connection's mutex, except acknowledged, which is a signal.
type binanceLiveStreamSubscription struct {
	streamName  string
	subscribers map[*binanceLiveStreamSubscriber]struct{}

	// waiters counts follows still waiting for the venue's answer, so the stream is not dropped from under them.
	waiters int

	// requestId is the outstanding SUBSCRIBE; acknowledged closes when the venue answers it either way.
	requestId    int64
	acknowledged chan struct{}
	isAnswered   bool
	isRefused    bool
	refusal      error
}

// acknowledge records the venue's yes; a stream already answered keeps its first answer.
func (b *binanceLiveStreamSubscription) acknowledge() {
	if b.isAnswered {
		return
	}
	b.isAnswered = true
	close(b.acknowledged)
}

// refuse records the venue's no, which every waiting follow then returns.
func (b *binanceLiveStreamSubscription) refuse(refusal error) {
	if b.isAnswered {
		return
	}
	b.isAnswered = true
	b.isRefused = true
	b.refusal = refusal
	close(b.acknowledged)
}

// isUnused means nobody follows the stream and nobody is waiting to.
func (b *binanceLiveStreamSubscription) isUnused() bool {
	return b.waiters == 0 && len(b.subscribers) == 0
}
