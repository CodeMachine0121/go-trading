package position

// SignalVo is an indicator script's opinion about one candle; see SignalDomain.
type SignalVo string

const (
	// SignalBuy asks for a long: open when flat, reverse when short, nothing when already long.
	SignalBuy SignalVo = "buy"
	// SignalSell mirrors SignalBuy for a short.
	SignalSell SignalVo = "sell"
	// SignalHold leaves any position as it is and records no trade.
	SignalHold SignalVo = "hold"
)

// SignalIndicatorKey is the internal key the script runner files a signal-kind result under.
const SignalIndicatorKey = "signal"

// TargetPositionVo is what a candle's opinion asks the account to hold afterwards; see SignalDomain.TargetPosition and BacktestAccountDomain.
type TargetPositionVo string

const (
	TargetPositionLong TargetPositionVo = "long"
	// TargetPositionShort is only requested by contract trading modes (see ContractTradingModeDomain.TargetFor).
	TargetPositionShort TargetPositionVo = "short"
	// TargetPositionFlat asks to close everything, unlike TargetPositionUnchanged, which has no opinion.
	TargetPositionFlat TargetPositionVo = "flat"
	// TargetPositionUnchanged keeps whatever is held.
	TargetPositionUnchanged TargetPositionVo = "unchanged"
)

// WantsPosition answers for the spot account only; contract accounts check direction instead (see ContractBacktestAccountDomain.Apply).
func (targetPositionVo TargetPositionVo) WantsPosition() bool {
	return targetPositionVo == TargetPositionLong
}
