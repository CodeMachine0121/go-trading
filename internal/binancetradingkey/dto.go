package binancetradingkey

import "time"

// BinanceTradingKeyDto has no field for the secret key or the whole API key, so no route can leak either; Configured
// false is a normal state.
type BinanceTradingKeyDto struct {
	Configured      bool      `json:"configured"`
	ApiKeyTail      string    `json:"apiKeyTail"`
	TradableMarkets []string  `json:"tradableMarkets"`
	ConfiguredAt    time.Time `json:"configuredAt"`
}

// BinanceTradingKeyStatusDto is what a connector may read: not even the API key tail, so a separate type rather than a
// masked BinanceTradingKeyDto.
type BinanceTradingKeyStatusDto struct {
	Configured      bool      `json:"configured"`
	TradableMarkets []string  `json:"tradableMarkets"`
	ConfiguredAt    time.Time `json:"configuredAt"`
}

// BinanceTradingKeyWriteDto is inbound only; the owner comes from the request's credentials.
type BinanceTradingKeyWriteDto struct {
	ApiKey    string
	SecretKey string
}
