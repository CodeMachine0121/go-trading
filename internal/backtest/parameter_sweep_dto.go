package backtest

// ParameterSweepDto is the one or two axes a sweep varies; it travels inside the run's request so a stored sweep replays as submitted.
type ParameterSweepDto struct {
	Axes []ParameterSweepAxisDto `json:"axes"`
}
