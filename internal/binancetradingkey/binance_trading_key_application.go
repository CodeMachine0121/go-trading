package binancetradingkey

import (
	"context"
)

type BinanceTradingKeyApplication struct {
	binanceTradingKeyService *BinanceTradingKeyService
}

func NewBinanceTradingKeyApplication(
	binanceTradingKeyService *BinanceTradingKeyService,
) *BinanceTradingKeyApplication {
	return &BinanceTradingKeyApplication{binanceTradingKeyService: binanceTradingKeyService}
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) GetTradingKey(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.GetTradingKey(executionContext, userID)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) GetTradingKeyStatus(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyStatusDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.GetTradingKeyStatus(
		executionContext, userID)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) SaveTradingKey(
	executionContext context.Context, userID uint, writeDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.SaveTradingKey(
		executionContext, userID, writeDto)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) RemoveTradingKey(
	executionContext context.Context, userID uint,
) error {
	return binanceTradingKeyApplication.binanceTradingKeyService.RemoveTradingKey(executionContext, userID)
}
