package binance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

// signedRequestWindow is Binance's default recvWindow, stated explicitly.
const signedRequestWindow = 5 * time.Second

// binanceSignedRequest is one request made as an account. The address carries no query, and neither key string ever appears in an error.
type binanceSignedRequest struct {
	method     string
	address    string
	parameters url.Values
	credential binancetradingkey.TradingKeyCredentialVo
}

// binanceUnbuildableRequestError says the request never left, so nothing it asked for can have happened; it reads as its cause.
type binanceUnbuildableRequestError struct {
	cause error
}

func (unbuildableRequestError binanceUnbuildableRequestError) Error() string {
	return unbuildableRequestError.cause.Error()
}

func (unbuildableRequestError binanceUnbuildableRequestError) Unwrap() error {
	return unbuildableRequestError.cause
}

// sendThrough stamps the request, signs its parameters into the query string, which the venue accepts for every method, and sends it once; the caller closes the body of the answer.
func (signedRequest binanceSignedRequest) sendThrough(
	executionContext context.Context, httpClient *http.Client, stampedAt time.Time,
) (*http.Response, error) {
	stampedParameters := url.Values{}
	maps.Copy(stampedParameters, signedRequest.parameters)
	stampedParameters.Set("timestamp", strconv.FormatInt(stampedAt.UnixMilli(), 10))
	stampedParameters.Set("recvWindow", strconv.FormatInt(signedRequestWindow.Milliseconds(), 10))
	unsignedQuery := stampedParameters.Encode()
	signer := hmac.New(sha256.New, []byte(signedRequest.credential.SecretKey))
	signer.Write([]byte(unsignedQuery))
	signedQuery := unsignedQuery + "&signature=" + hex.EncodeToString(signer.Sum(nil))

	request, buildError := http.NewRequestWithContext(
		executionContext, signedRequest.method, signedRequest.address+"?"+signedQuery, nil)
	if buildError != nil {
		return nil, binanceUnbuildableRequestError{cause: buildError}
	}
	request.Header.Set("X-MBX-APIKEY", signedRequest.credential.ApiKey)

	return httpClient.Do(request)
}
