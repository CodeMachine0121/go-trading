package binance

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

const apiRestrictionsPath = "/sapi/v1/account/apiRestrictions"

// BinanceTradingKeyVerificationProxy asks Binance which permissions a key has with a signed request; neither key string ever appears in an error.
type BinanceTradingKeyVerificationProxy struct {
	apiBaseUrl string
	httpClient *http.Client
	now        func() time.Time
}

func NewBinanceTradingKeyVerificationProxy(
	apiBaseUrl string, httpClient *http.Client, now func() time.Time,
) *BinanceTradingKeyVerificationProxy {
	return &BinanceTradingKeyVerificationProxy{
		apiBaseUrl: strings.TrimRight(apiBaseUrl, "/"),
		httpClient: httpClient,
		now:        now,
	}
}

// VerifyTradingKey maps every Binance outcome, including unrecognised ones, to a verification; it never returns an error because nothing it can fail on is the caller's to fix.
func (verificationProxy *BinanceTradingKeyVerificationProxy) VerifyTradingKey(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo,
) (binancetradingkey.TradingKeyVerificationVo, error) {
	response, requestError := binanceSignedRequest{
		method: http.MethodGet, address: verificationProxy.apiBaseUrl + apiRestrictionsPath, credential: credential,
	}.sendThrough(executionContext, verificationProxy.httpClient, verificationProxy.now())
	if requestError != nil {
		timeoutError, isNetworkError := errors.AsType[net.Error](requestError)
		if errors.Is(requestError, context.DeadlineExceeded) || (isNetworkError && timeoutError.Timeout()) {
			return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureTimedOut}, nil
		}

		return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureUnreachable}, nil
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		errorResponse := binanceErrorResponse{}
		decodeError := json.NewDecoder(response.Body).Decode(&errorResponse)
		if (decodeError == nil && errorResponse.BlamesTheKey()) ||
			response.StatusCode == http.StatusUnauthorized {
			return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureKeyRejected}, nil
		}

		return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureUnreachable}, nil
	}

	restrictions := binanceApiRestrictionsResponse{}
	if decodeError := json.NewDecoder(response.Body).Decode(&restrictions); decodeError != nil {
		timeoutError, isNetworkError := errors.AsType[net.Error](decodeError)
		if isNetworkError && timeoutError.Timeout() {
			return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureTimedOut}, nil
		}

		return binancetradingkey.TradingKeyVerificationVo{FailureReason: binancetradingkey.TradingKeyVerificationFailureUnreachable}, nil
	}

	return binancetradingkey.TradingKeyVerificationVo{
		FailureReason:          binancetradingkey.TradingKeyVerificationFailureNone,
		SpotTradingEnabled:     restrictions.EnableSpotAndMarginTrading,
		ContractTradingEnabled: restrictions.EnableFutures,
	}, nil
}
