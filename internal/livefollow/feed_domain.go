package livefollow

import (
	"time"
)

// LiveKCandleSnapshotDomain is a live candle as the replica on duty passes it to the others: the candle and when the source last reported it.
type LiveKCandleSnapshotDomain struct {
	liveKCandle LiveKCandleVo
	observedAt  time.Time
}

func NewLiveKCandleSnapshotDomain(liveKCandle LiveKCandleVo, observedAt time.Time) LiveKCandleSnapshotDomain {
	return LiveKCandleSnapshotDomain{liveKCandle: liveKCandle, observedAt: observedAt.UTC()}
}

func (liveKCandleSnapshotDomain LiveKCandleSnapshotDomain) ToEntity() LiveKCandleSnapshot {
	liveKCandle := liveKCandleSnapshotDomain.liveKCandle

	return LiveKCandleSnapshot{
		Symbol:              liveKCandle.Symbol,
		OpenTime:            liveKCandle.OpenTime.UTC(),
		Open:                liveKCandle.Open,
		High:                liveKCandle.High,
		Low:                 liveKCandle.Low,
		Close:               liveKCandle.Close,
		Volume:              liveKCandle.Volume,
		QuoteVolume:         liveKCandle.QuoteVolume,
		TakerBuyBaseVolume:  liveKCandle.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: liveKCandle.TakerBuyQuoteVolume,
		Closed:              liveKCandle.Closed,
		ObservedAt:          liveKCandleSnapshotDomain.observedAt,
	}
}
