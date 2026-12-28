package strategybot

// StrategyBotNotificationsDto says which conclusions send their round message; turning one off never stops the
// conclusion itself.
type StrategyBotNotificationsDto struct {
	NotifiesBuy  bool `json:"buy"`
	NotifiesSell bool `json:"sell"`
	// NotifiesHold sends one message when a watched symbol returns to holding.
	NotifiesHold bool `json:"hold"`
}

// StrategyBotNotificationsWriteDto leaves out what was not said: the default on create, the stored setting on rewrite.
type StrategyBotNotificationsWriteDto struct {
	Buy  *bool
	Sell *bool
	Hold *bool
}
