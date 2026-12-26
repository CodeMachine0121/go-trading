package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// EquityPointVo is the total value after one candle closed; there is exactly one per candle.
type EquityPointVo struct {
	OpenTime time.Time
	Equity   decimal.Decimal
}

func (equityPointVo EquityPointVo) ToDto() EquityPointDto {
	return EquityPointDto{
		OpenTime: equityPointVo.OpenTime.UTC(),
		Equity:   equityPointVo.Equity,
	}
}
