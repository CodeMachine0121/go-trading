package position

// SignalDomain is one candle's buy/sell/hold opinion from a signal-kind script; the runner has already rejected any other value.
type SignalDomain struct {
	value SignalVo
}

// NewSignalDomain wraps a signal that was already concluded, e.g. a combined strategy replay or a bot round.
func NewSignalDomain(signal SignalVo) SignalDomain {
	return SignalDomain{value: signal}
}

func (signalDomain SignalDomain) Value() SignalVo {
	return signalDomain.value
}

// InWords keeps the script's own vocabulary so readers can trace a conclusion back to its sources; unknown values are shown verbatim rather than guessed.
func (signalDomain SignalDomain) InWords() string {
	switch signalDomain.value {
	case SignalBuy:
		return "買入"
	case SignalSell:
		return "賣出"
	case SignalHold:
		return "持有"
	}

	return string(signalDomain.value)
}

// TargetPosition maps buy to long and sell to flat; hold and unrecognised values leave the position unchanged so an unknown signal never closes positions.
func (signalDomain SignalDomain) TargetPosition() TargetPositionVo {
	switch signalDomain.value {
	case SignalBuy:
		return TargetPositionLong
	case SignalSell:
		return TargetPositionFlat
	}

	return TargetPositionUnchanged
}

// HeadlineVerb renders sell as 出場 because the reader is often already flat and cannot act on 賣出.
func (signalDomain SignalDomain) HeadlineVerb() string {
	if signalDomain.value == SignalSell {
		return "出場"
	}

	return signalDomain.InWords()
}
