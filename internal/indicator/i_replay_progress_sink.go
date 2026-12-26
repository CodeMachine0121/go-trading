package indicator

//go:generate go tool mockgen -source=i_replay_progress_sink.go -destination=i_replay_progress_sink_mock.go -package=indicator -self_package=github.com/CodeMachine0121/go-trading/internal/indicator -mock_names=IReplayProgressSink=MockReplayProgressSink

// IReplayProgressSink hears how far a replay has got, bar by bar, so a run that outlives its request can be watched.
type IReplayProgressSink interface {
	ReplayAdvanced(completedBarCount int, totalBarCount int)
}
