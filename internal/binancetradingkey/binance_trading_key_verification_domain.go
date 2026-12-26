package binancetradingkey

// BinanceTradingKeyVerificationDomain turns the exchange's answer into the markets to record, or the reason the key is refused.
type BinanceTradingKeyVerificationDomain struct {
	verification TradingKeyVerificationVo
}

func NewBinanceTradingKeyVerificationDomain(
	verification TradingKeyVerificationVo,
) BinanceTradingKeyVerificationDomain {
	return BinanceTradingKeyVerificationDomain{verification: verification}
}

// TradableMarkets refuses an accepted key with neither trading permission, since a read-only key can never place an order.
func (verificationDomain BinanceTradingKeyVerificationDomain) TradableMarkets() (TradableMarketsDomain, error) {
	if verificationDomain.verification.FailureReason != TradingKeyVerificationFailureNone {
		return TradableMarketsDomain{}, BinanceTradingKeyVerificationError{
			Reason: verificationDomain.verification.FailureReason,
		}
	}

	tradableMarkets := NewTradableMarketsDomain(
		verificationDomain.verification.SpotTradingEnabled,
		verificationDomain.verification.ContractTradingEnabled)
	if tradableMarkets.IsEmpty() {
		return TradableMarketsDomain{}, BinanceTradingKeyVerificationError{
			Reason: TradingKeyVerificationFailureNoTradingPermission,
		}
	}

	return tradableMarkets, nil
}
