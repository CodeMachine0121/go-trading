package contractkcandle

// ContractKCandleSeriesDto is not stored; candles are earliest first.
type ContractKCandleSeriesDto struct {
	Symbol   string               `json:"symbol"`
	Interval string               `json:"interval"`
	KCandles []ContractKCandleDto `json:"kCandles"`
}
