package exchange

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
)

const (
	positionModePath  = "/fapi/v1/positionSide/dual"
	positionRiskPath  = "/fapi/v3/positionRisk"
	marginTypePath    = "/fapi/v1/marginType"
	leveragePath      = "/fapi/v1/leverage"
	contractOrderPath = "/fapi/v1/order"
	// algoOrderPath is where the venue keeps conditional orders such as stop-market and take-profit-market.
	algoOrderPath = "/fapi/v1/algoOrder"
)

// unreadableAnswer is an answer that came back but could not be read, so whether the call did anything is unknown.
var unreadableAnswer = autoorder.ContractOrderCallVo{
	Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "看不懂幣安的回覆"}

// BinanceContractOrderProxy trades USDT-margined perpetual contracts with signed requests; neither key string ever appears in what it returns.
type BinanceContractOrderProxy struct {
	apiBaseUrl string
	httpClient *http.Client
	clockProxy domaininterface.IClockProxy
}

func NewBinanceContractOrderProxy(
	apiBaseUrl string, httpClient *http.Client, clockProxy domaininterface.IClockProxy,
) *BinanceContractOrderProxy {
	return &BinanceContractOrderProxy{
		apiBaseUrl: strings.TrimRight(apiBaseUrl, "/"),
		httpClient: httpClient,
		clockProxy: clockProxy,
	}
}

func (contractOrderProxy *BinanceContractOrderProxy) ReadPositionMode(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo,
) (bool, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodGet, positionModePath,
		url.Values{})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return false, call
	}

	var positionMode binancePositionModeResponse
	if decodeError := json.Unmarshal(body, &positionMode); decodeError != nil {
		return false, unreadableAnswer
	}

	return positionMode.DualSidePosition, call
}

// ReadPosition adds up every row on each side, so a one-way net position and a hedge-mode pair read the same.
func (contractOrderProxy *BinanceContractOrderProxy) ReadPosition(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string,
) (autoorder.ContractExchangePositionVo, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodGet, positionRiskPath,
		url.Values{"symbol": {symbol}})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractExchangePositionVo{}, call
	}

	var positionRows []binancePositionRiskResponse
	if decodeError := json.Unmarshal(body, &positionRows); decodeError != nil {
		return autoorder.ContractExchangePositionVo{}, unreadableAnswer
	}

	position := autoorder.ContractExchangePositionVo{LongQuantity: decimal.Zero, ShortQuantity: decimal.Zero}
	for _, positionRow := range positionRows {
		amount, parseError := decimal.NewFromString(positionRow.PositionAmt)
		if parseError != nil {
			return autoorder.ContractExchangePositionVo{}, autoorder.ContractOrderCallVo{
				Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "看不懂幣安回覆的倉位"}
		}

		switch {
		case positionRow.PositionSide == "SHORT" || amount.IsNegative():
			position.ShortQuantity = position.ShortQuantity.Add(amount.Abs())
		default:
			position.LongQuantity = position.LongQuantity.Add(amount.Abs())
		}
	}

	return position, call
}

func (contractOrderProxy *BinanceContractOrderProxy) PrepareIsolatedLeverage(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, leverage int,
) autoorder.ContractOrderCallVo {
	_, marginTypeCall := contractOrderProxy.send(executionContext, credential, http.MethodPost, marginTypePath,
		url.Values{"symbol": {symbol}, "marginType": {"ISOLATED"}})
	if marginTypeCall.Failure != autoorder.ContractOrderFailureNone {
		return marginTypeCall
	}

	_, leverageCall := contractOrderProxy.send(executionContext, credential, http.MethodPost, leveragePath,
		url.Values{"symbol": {symbol}, "leverage": {strconv.Itoa(leverage)}})

	return leverageCall
}

func (contractOrderProxy *BinanceContractOrderProxy) PlaceMarketOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractMarketOrderVo,
) (autoorder.ContractOrderFillVo, autoorder.ContractOrderCallVo) {
	parameters := url.Values{
		"symbol":           {order.Symbol},
		"side":             {string(order.Side)},
		"type":             {"MARKET"},
		"quantity":         {order.Quantity.String()},
		"newClientOrderId": {order.ClientOrderID},
		"newOrderRespType": {"RESULT"},
	}
	if order.ReduceOnly {
		parameters.Set("reduceOnly", "true")
	}

	body, call := contractOrderProxy.send(executionContext, credential, http.MethodPost, contractOrderPath,
		parameters)
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractOrderFillVo{}, call
	}

	return contractOrderProxy.fillOf(body)
}

func (contractOrderProxy *BinanceContractOrderProxy) FindMarketOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
) (autoorder.ContractOrderFillVo, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodGet, contractOrderPath,
		url.Values{"symbol": {symbol}, "origClientOrderId": {clientOrderID}})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractOrderFillVo{}, call
	}

	return contractOrderProxy.fillOf(body)
}

func (contractOrderProxy *BinanceContractOrderProxy) PlaceLimitOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractLimitOrderVo,
) (autoorder.ContractOrderStateVo, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodPost, contractOrderPath, url.Values{
		"symbol":           {order.Symbol},
		"side":             {string(order.Side)},
		"type":             {"LIMIT"},
		"timeInForce":      {"GTC"},
		"quantity":         {order.Quantity.String()},
		"price":            {order.Price.String()},
		"newClientOrderId": {order.ClientOrderID},
		"newOrderRespType": {"RESULT"},
	})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractOrderStateVo{}, call
	}

	return contractOrderProxy.stateOf(body)
}

func (contractOrderProxy *BinanceContractOrderProxy) FindOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
) (autoorder.ContractOrderStateVo, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodGet, contractOrderPath,
		url.Values{"symbol": {symbol}, "origClientOrderId": {clientOrderID}})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractOrderStateVo{}, call
	}

	return contractOrderProxy.stateOf(body)
}

func (contractOrderProxy *BinanceContractOrderProxy) CancelOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
) (autoorder.ContractOrderStateVo, autoorder.ContractOrderCallVo) {
	body, call := contractOrderProxy.send(executionContext, credential, http.MethodDelete, contractOrderPath,
		url.Values{"symbol": {symbol}, "origClientOrderId": {clientOrderID}})
	if call.Failure != autoorder.ContractOrderFailureNone {
		return autoorder.ContractOrderStateVo{}, call
	}

	return contractOrderProxy.stateOf(body)
}

// PlaceProtectiveOrder triggers on the mark price, so a momentary spike in the last trade does not close the position.
func (contractOrderProxy *BinanceContractOrderProxy) PlaceProtectiveOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, order autoorder.ContractProtectiveOrderVo,
) autoorder.ContractOrderCallVo {
	orderType := "STOP_MARKET"
	if order.Kind == autoorder.ContractProtectiveOrderTakeProfit {
		orderType = "TAKE_PROFIT_MARKET"
	}

	_, call := contractOrderProxy.send(executionContext, credential, http.MethodPost, algoOrderPath, url.Values{
		"algoType":     {"CONDITIONAL"},
		"symbol":       {order.Symbol},
		"side":         {string(order.Side)},
		"type":         {orderType},
		"quantity":     {order.Quantity.String()},
		"triggerPrice": {order.TriggerPrice.String()},
		"workingType":  {"MARK_PRICE"},
		"reduceOnly":   {"true"},
		"clientAlgoId": {order.ClientOrderID},
	})

	return call
}

func (contractOrderProxy *BinanceContractOrderProxy) FindProtectiveOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
) autoorder.ContractOrderCallVo {
	_, call := contractOrderProxy.send(executionContext, credential, http.MethodGet, algoOrderPath,
		url.Values{"symbol": {symbol}, "clientAlgoId": {clientOrderID}})

	return call
}

func (contractOrderProxy *BinanceContractOrderProxy) CancelProtectiveOrder(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, symbol string, clientOrderID string,
) autoorder.ContractOrderCallVo {
	_, call := contractOrderProxy.send(executionContext, credential, http.MethodDelete, algoOrderPath,
		url.Values{"symbol": {symbol}, "clientAlgoId": {clientOrderID}})
	if call.Failure == autoorder.ContractOrderFailureNotFound {
		return autoorder.ContractOrderCallVo{}
	}

	return call
}

// fillOf reads an order that executed nothing as still working when it is open, and as refused when the venue let it lapse.
func (contractOrderProxy *BinanceContractOrderProxy) fillOf(body []byte) (autoorder.ContractOrderFillVo, autoorder.ContractOrderCallVo) {
	var orderResponse binanceContractOrderResponse
	if decodeError := json.Unmarshal(body, &orderResponse); decodeError != nil {
		return autoorder.ContractOrderFillVo{}, unreadableAnswer
	}

	executedQuantity, quantityError := decimal.NewFromString(orderResponse.ExecutedQty)
	averagePrice, priceError := decimal.NewFromString(orderResponse.AvgPrice)
	if quantityError != nil || priceError != nil {
		return autoorder.ContractOrderFillVo{}, autoorder.ContractOrderCallVo{
			Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "看不懂幣安回覆的成交"}
	}

	if !executedQuantity.IsPositive() {
		if orderResponse.Status == "NEW" || orderResponse.Status == "PARTIALLY_FILLED" {
			return autoorder.ContractOrderFillVo{}, autoorder.ContractOrderCallVo{
				Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "幣安還在處理這一筆"}
		}

		return autoorder.ContractOrderFillVo{}, autoorder.ContractOrderCallVo{
			Failure:         autoorder.ContractOrderFailureVenueRefused,
			ExchangeMessage: fmt.Sprintf("幣安沒有成交這一筆（%s）", orderResponse.Status)}
	}

	return autoorder.ContractOrderFillVo{ExecutedQuantity: executedQuantity, AveragePrice: averagePrice}, autoorder.ContractOrderCallVo{}
}

// stateOf reads any status the venue does not describe as open or filled as ended, since nothing more will execute on it.
func (contractOrderProxy *BinanceContractOrderProxy) stateOf(body []byte) (autoorder.ContractOrderStateVo, autoorder.ContractOrderCallVo) {
	var orderResponse binanceContractOrderResponse
	if decodeError := json.Unmarshal(body, &orderResponse); decodeError != nil {
		return autoorder.ContractOrderStateVo{}, unreadableAnswer
	}

	executedQuantity, quantityError := decimal.NewFromString(orderResponse.ExecutedQty)
	averagePrice, priceError := decimal.NewFromString(orderResponse.AvgPrice)
	if quantityError != nil || priceError != nil {
		return autoorder.ContractOrderStateVo{}, autoorder.ContractOrderCallVo{
			Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "看不懂幣安回覆的成交"}
	}

	progress := autoorder.ContractOrderEnded
	switch orderResponse.Status {
	case "NEW", "PARTIALLY_FILLED":
		progress = autoorder.ContractOrderWorking
	case "FILLED":
		progress = autoorder.ContractOrderFilled
	}

	return autoorder.ContractOrderStateVo{
		ExchangeOrderID:  orderResponse.OrderID.String(),
		Progress:         progress,
		ExecutedQuantity: executedQuantity,
		AveragePrice:     averagePrice,
	}, autoorder.ContractOrderCallVo{}
}

// send signs the parameters into the query string, which the venue accepts for every method, and sorts whatever comes back by what can be done about it.
// A request that may have reached the venue without a clear answer is uncertain, never failed, since what it asked for may have happened.
func (contractOrderProxy *BinanceContractOrderProxy) send(
	executionContext context.Context, credential binancetradingkey.TradingKeyCredentialVo, method string, path string,
	parameters url.Values,
) ([]byte, autoorder.ContractOrderCallVo) {
	parameters.Set("timestamp", strconv.FormatInt(contractOrderProxy.clockProxy.Now().UnixMilli(), 10))
	parameters.Set("recvWindow", strconv.FormatInt(signedRequestWindow.Milliseconds(), 10))
	unsignedQuery := parameters.Encode()
	signer := hmac.New(sha256.New, []byte(credential.SecretKey))
	signer.Write([]byte(unsignedQuery))
	signedQuery := unsignedQuery + "&signature=" + hex.EncodeToString(signer.Sum(nil))

	request, buildError := http.NewRequestWithContext(executionContext, method,
		contractOrderProxy.apiBaseUrl+path+"?"+signedQuery, nil)
	if buildError != nil {
		return nil, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureOtherRefusal, ExchangeMessage: "無法組出這個請求"}
	}
	request.Header.Set("X-MBX-APIKEY", credential.ApiKey)

	response, requestError := contractOrderProxy.httpClient.Do(request)
	if requestError != nil {
		return nil, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "連不上幣安"}
	}
	defer func() { _ = response.Body.Close() }()

	body, readError := io.ReadAll(response.Body)
	if readError != nil {
		return nil, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "幣安的回覆沒有讀完"}
	}

	if response.StatusCode >= http.StatusInternalServerError ||
		response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusTeapot {
		return nil, autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: "幣安暫時無法處理"}
	}

	if response.StatusCode != http.StatusOK {
		return nil, contractOrderProxy.failureOf(response.StatusCode, body, path)
	}

	return body, autoorder.ContractOrderCallVo{}
}

func (contractOrderProxy *BinanceContractOrderProxy) failureOf(
	statusCode int, body []byte, path string,
) autoorder.ContractOrderCallVo {
	errorResponse := binanceErrorResponse{}
	if decodeError := json.Unmarshal(body, &errorResponse); decodeError != nil {
		if statusCode == http.StatusUnauthorized {
			return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected}
		}

		return autoorder.ContractOrderCallVo{
			Failure: autoorder.ContractOrderFailureOtherRefusal, ExchangeMessage: fmt.Sprintf("HTTP %d", statusCode)}
	}

	message := errorResponse.Message
	switch {
	case path == marginTypePath && errorResponse.Code == marginTypeAlreadySetCode:
		return autoorder.ContractOrderCallVo{}
	case errorResponse.BlamesTheKey() || statusCode == http.StatusUnauthorized:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureKeyRejected, ExchangeMessage: message}
	case insufficientBalanceCodes[errorResponse.Code]:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureInsufficientBalance, ExchangeMessage: message}
	case venueRefusedCodes[errorResponse.Code]:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureVenueRefused, ExchangeMessage: message}
	case accountSettingRefusedCodes[errorResponse.Code]:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureAccountSettingRefused, ExchangeMessage: message}
	case orderNotFoundCodes[errorResponse.Code]:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureNotFound, ExchangeMessage: message}
	case unknownOutcomeCodes[errorResponse.Code]:
		return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureUncertain, ExchangeMessage: message}
	}

	return autoorder.ContractOrderCallVo{Failure: autoorder.ContractOrderFailureOtherRefusal, ExchangeMessage: message}
}
