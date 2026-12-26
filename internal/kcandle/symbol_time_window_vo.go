package kcandle

import "time"

// SymbolTimeWindowVo is one symbol's time window, both ends included.
type SymbolTimeWindowVo struct {
	Symbol    string
	StartTime time.Time
	EndTime   time.Time
}
