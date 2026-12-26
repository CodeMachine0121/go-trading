package backtest

import (
	"time"

	"github.com/shopspring/decimal"
)

// DailyCloseVo is a symbol's last price on one of its market's own dates, written as UTC midnight.
type DailyCloseVo struct {
	Date  time.Time
	Close decimal.Decimal
}
