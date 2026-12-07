package marketdata

// binanceLiveStreamSubscription is one stream on a connection and everyone following it; its fields are only touched under the owning connection's mutex, except acknowledged, which is a signal.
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
func (subscription *binanceLiveStreamSubscription) acknowledge() {
	if subscription.isAnswered {
		return
	}
	subscription.isAnswered = true
	close(subscription.acknowledged)
}

// refuse records the venue's no, which every waiting follow then returns.
func (subscription *binanceLiveStreamSubscription) refuse(refusal error) {
	if subscription.isAnswered {
		return
	}
	subscription.isAnswered = true
	subscription.isRefused = true
	subscription.refusal = refusal
	close(subscription.acknowledged)
}

// isUnused means nobody follows the stream and nobody is waiting to.
func (subscription *binanceLiveStreamSubscription) isUnused() bool {
	return subscription.waiters == 0 && len(subscription.subscribers) == 0
}
