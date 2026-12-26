package binancetradingkey

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// apiKeyTailLength is a constant, not a setting, so the mask cannot be widened by configuration.
const apiKeyTailLength = 4

// BinanceTradingKeyDomain is a validated pair of trading key strings, both trimmed because pasted blanks are never intended.
type BinanceTradingKeyDomain struct {
	apiKey    string
	secretKey string
}

func NewBinanceTradingKeyDomain(
	binanceTradingKeyWriteDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDomain, error) {
	apiKey := strings.TrimSpace(binanceTradingKeyWriteDto.ApiKey)
	if apiKey == "" {
		return BinanceTradingKeyDomain{}, fmt.Errorf(
			"%w: 必須給 API Key", ErrBinanceTradingKeyValidation)
	}

	secretKey := strings.TrimSpace(binanceTradingKeyWriteDto.SecretKey)
	if secretKey == "" {
		return BinanceTradingKeyDomain{}, fmt.Errorf(
			"%w: 必須給 Secret Key", ErrBinanceTradingKeyValidation)
	}

	// A key pasted across lines can never be sent, so it is refused here rather than blamed on Binance.
	breaksInside := func(character rune) bool { return unicode.IsSpace(character) || unicode.IsControl(character) }
	if strings.ContainsFunc(apiKey, breaksInside) {
		return BinanceTradingKeyDomain{}, fmt.Errorf(
			"%w: API Key 中間不能有空白或換行", ErrBinanceTradingKeyValidation)
	}
	if strings.ContainsFunc(secretKey, breaksInside) {
		return BinanceTradingKeyDomain{}, fmt.Errorf(
			"%w: Secret Key 中間不能有空白或換行", ErrBinanceTradingKeyValidation)
	}

	return BinanceTradingKeyDomain{apiKey: apiKey, secretKey: secretKey}, nil
}

func (binanceTradingKeyDomain BinanceTradingKeyDomain) ToCredentialVo() TradingKeyCredentialVo {
	return TradingKeyCredentialVo{
		ApiKey:    binanceTradingKeyDomain.apiKey,
		SecretKey: binanceTradingKeyDomain.secretKey,
	}
}

// ToEntity takes already-sealed strings because sealing is crypto the domain must not know; a key no longer than the tail shows no tail, so the mask never reveals a whole key.
func (binanceTradingKeyDomain BinanceTradingKeyDomain) ToEntity(
	userID uint, sealedApiKey string, sealedSecretKey string, tradableMarkets TradableMarketsDomain,
) BinanceTradingKey {
	apiKeyTail := ""
	if len(binanceTradingKeyDomain.apiKey) > apiKeyTailLength {
		apiKeyTail = binanceTradingKeyDomain.apiKey[len(binanceTradingKeyDomain.apiKey)-apiKeyTailLength:]
	}

	return BinanceTradingKey{
		UserID:                 userID,
		SealedApiKey:           sealedApiKey,
		SealedSecretKey:        sealedSecretKey,
		ApiKeyTail:             apiKeyTail,
		SpotTradingEnabled:     tradableMarkets.Covers(market.TradableMarketSpot),
		ContractTradingEnabled: tradableMarkets.Covers(market.TradableMarketContract),
	}
}

// ErrBinanceTradingKeyValidation wraps a message naming the broken rule of a trading key.
var ErrBinanceTradingKeyValidation = errors.New("binance trading key validation failed")

// ErrBinanceTradingKeyNotConfigured is a normal state for reads, never shown as a failure.
var ErrBinanceTradingKeyNotConfigured = errors.New("尚未完成幣安交易金鑰設定")

// ErrBinanceTradingKeyWithoutSpotTrading means the stored key may not trade spot.
var ErrBinanceTradingKeyWithoutSpotTrading = errors.New("這組幣安交易金鑰沒有現貨交易權限")

// ErrBinanceTradingKeyWithoutContractTrading means the stored key may not trade contracts.
var ErrBinanceTradingKeyWithoutContractTrading = errors.New("這組幣安交易金鑰沒有合約交易權限")

// ErrBinanceTradingKeySealUnavailable is the system's failure, not the caller's; storing unsealed is never the fallback.
var ErrBinanceTradingKeySealUnavailable = errors.New("系統目前無法安全保存幣安交易金鑰")

// ErrBinanceTradingKeyVerificationFailed matches every BinanceTradingKeyVerificationError.
var ErrBinanceTradingKeyVerificationFailed = errors.New("binance trading key verification failed")

// BinanceTradingKeyVerificationError carries the named reason to the HTTP layer so callers can tell the four refusals apart without parsing text.
type BinanceTradingKeyVerificationError struct {
	Reason TradingKeyVerificationFailureVo
}

func (verificationError BinanceTradingKeyVerificationError) Error() string {
	switch verificationError.Reason {
	case TradingKeyVerificationFailureKeyRejected:
		return "幣安不接受這組金鑰，請確認 API Key 與 Secret Key 後重新填寫"
	case TradingKeyVerificationFailureTimedOut:
		return "等幣安回答等太久，這次沒有存成，請稍後再試"
	case TradingKeyVerificationFailureNoTradingPermission:
		return "這組幣安交易金鑰沒有任何交易權限，請到幣安開啟現貨或合約交易權限"
	default:
		return "連不上幣安，請稍後再試"
	}
}

func (verificationError BinanceTradingKeyVerificationError) Is(target error) bool {
	return target == ErrBinanceTradingKeyVerificationFailed
}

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

// TradableMarketsDomain is which kinds of trading a stored trading key may do, and therefore which kinds of bot may switch auto order on.
type TradableMarketsDomain struct {
	spotTradingEnabled     bool
	contractTradingEnabled bool
}

func NewTradableMarketsDomain(spotTradingEnabled bool, contractTradingEnabled bool) TradableMarketsDomain {
	return TradableMarketsDomain{
		spotTradingEnabled:     spotTradingEnabled,
		contractTradingEnabled: contractTradingEnabled,
	}
}

// NewTradableMarketsDomainOf reads the markets back from their stored spellings, ignoring unknown ones so they never grant anything.
func NewTradableMarketsDomainOf(tradableMarkets []string) TradableMarketsDomain {
	tradableMarketsDomain := TradableMarketsDomain{}
	for _, tradableMarket := range tradableMarkets {
		switch market.TradableMarketVo(tradableMarket) {
		case market.TradableMarketSpot:
			tradableMarketsDomain.spotTradingEnabled = true
		case market.TradableMarketContract:
			tradableMarketsDomain.contractTradingEnabled = true
		}
	}

	return tradableMarketsDomain
}

func (tradableMarketsDomain TradableMarketsDomain) IsEmpty() bool {
	return !tradableMarketsDomain.spotTradingEnabled && !tradableMarketsDomain.contractTradingEnabled
}

func (tradableMarketsDomain TradableMarketsDomain) Covers(tradableMarket market.TradableMarketVo) bool {
	switch tradableMarket {
	case market.TradableMarketSpot:
		return tradableMarketsDomain.spotTradingEnabled
	case market.TradableMarketContract:
		return tradableMarketsDomain.contractTradingEnabled
	default:
		return false
	}
}

// RequireCovering refuses a bot kind these markets cannot trade; blank kinds are spot, as every bot stored before kinds existed is a spot bot.
func (tradableMarketsDomain TradableMarketsDomain) RequireCovering(botMarketDataKind string) error {
	if market.MarketDataKindVo(botMarketDataKind) == market.MarketDataKindContractKCandle {
		if !tradableMarketsDomain.contractTradingEnabled {
			return ErrBinanceTradingKeyWithoutContractTrading
		}

		return nil
	}

	if !tradableMarketsDomain.spotTradingEnabled {
		return ErrBinanceTradingKeyWithoutSpotTrading
	}

	return nil
}

// UncoveredBotMarketDataKinds names the stored bot kinds whose auto order must be switched off; blank is listed with spot because bots stored before kinds existed are spot bots.
func (tradableMarketsDomain TradableMarketsDomain) UncoveredBotMarketDataKinds() []string {
	uncoveredKinds := make([]string, 0, 3)
	if !tradableMarketsDomain.spotTradingEnabled {
		uncoveredKinds = append(uncoveredKinds, string(market.MarketDataKindKCandle), "")
	}
	if !tradableMarketsDomain.contractTradingEnabled {
		uncoveredKinds = append(uncoveredKinds, string(market.MarketDataKindContractKCandle))
	}

	return uncoveredKinds
}
