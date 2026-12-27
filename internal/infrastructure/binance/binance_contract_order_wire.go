package binance

import (
	"encoding/json"
	"net/http"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
)

// binancePositionModeResponse is the account's position mode; true holds long and short separately.
type binancePositionModeResponse struct {
	DualSidePosition bool `json:"dualSidePosition"`
}

// binancePositionRiskResponse is one row of the account's position on a contract; PositionAmt is signed in one-way mode.
type binancePositionRiskResponse struct {
	PositionAmt  string `json:"positionAmt"`
	PositionSide string `json:"positionSide"`
}

// binanceContractOrderResponse keeps only the order's venue id, its status, and how much was executed at what price.
type binanceContractOrderResponse struct {
	OrderID     json.Number `json:"orderId"`
	Status      string      `json:"status"`
	ExecutedQty string      `json:"executedQty"`
	AvgPrice    string      `json:"avgPrice"`
}

// contractOrderFailureCodes sorts the venue's refusals by what the owner has to do about them; codes not listed pass the venue's own words on unchanged.
var (
	insufficientBalanceCodes = map[int]bool{-2018: true, -2019: true}
	venueRefusedCodes        = map[int]bool{
		-1013: true, -1111: true, -2020: true, -4003: true, -4005: true, -4131: true, -4164: true,
	}
	accountSettingRefusedCodes = map[int]bool{-4028: true, -4047: true, -4048: true, -4061: true, -4161: true}
	orderNotFoundCodes         = map[int]bool{-2011: true, -2013: true}
	// unknownOutcomeCodes say the venue did not finish answering: the request may or may not have been carried out.
	unknownOutcomeCodes = map[int]bool{-1001: true, -1003: true, -1007: true, -1021: true}
)

// marginTypeAlreadySetCode answers a request to set the margin type the contract already has.
const marginTypeAlreadySetCode = -4046

// toContractOrderCallVo sorts a refusal by what the owner has to do about it; a margin type that is already set is no refusal.
func (errorResponse binanceErrorResponse) toContractOrderCallVo(statusCode int, path string) autoorder.ContractOrderCallVo {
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
