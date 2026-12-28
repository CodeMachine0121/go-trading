package binancetradingkey

// TradingKeyCredentialVo is the only type holding a whole secret key; it lives for one hop from domain to
// infrastructure and never travels back out.
type TradingKeyCredentialVo struct {
	ApiKey    string
	SecretKey string
}

// TradingKeyVerificationVo is the exchange's answer about a trading key; the permissions mean nothing unless
// FailureReason is none.
type TradingKeyVerificationVo struct {
	FailureReason          TradingKeyVerificationFailureVo
	SpotTradingEnabled     bool
	ContractTradingEnabled bool
}

// TradingKeyVerificationFailureVo is why the exchange would not take a trading key; the four stay distinct because each
// calls for a different fix.
type TradingKeyVerificationFailureVo string

const (
	TradingKeyVerificationFailureNone                TradingKeyVerificationFailureVo = ""
	TradingKeyVerificationFailureKeyRejected         TradingKeyVerificationFailureVo = "keyRejected"
	TradingKeyVerificationFailureUnreachable         TradingKeyVerificationFailureVo = "unreachable"
	TradingKeyVerificationFailureTimedOut            TradingKeyVerificationFailureVo = "timedOut"
	TradingKeyVerificationFailureNoTradingPermission TradingKeyVerificationFailureVo = "noTradingPermission"
)
