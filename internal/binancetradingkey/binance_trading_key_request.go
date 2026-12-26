package binancetradingkey

// BinanceTradingKeyRequest names no account, since the account comes from the sign-in.
type BinanceTradingKeyRequest struct {
	ApiKey    string `json:"apiKey"`
	SecretKey string `json:"secretKey"`
}

func (binanceTradingKeyRequest BinanceTradingKeyRequest) ToBinanceTradingKeyWriteDto() BinanceTradingKeyWriteDto {
	return BinanceTradingKeyWriteDto(binanceTradingKeyRequest)
}
