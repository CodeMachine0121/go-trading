package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// BinanceTradingKey is one person's Binance trading key; both strings are stored sealed and the API key tail kept separately so reads never unseal anything.
type BinanceTradingKey struct {
	ID              uint   `gorm:"column:id;primaryKey"`
	UserID          uint   `gorm:"column:user_id;not null;uniqueIndex:idx_binance_trading_keys_user_id"`
	SealedApiKey    string `gorm:"column:sealed_api_key;size:512;not null"`
	SealedSecretKey string `gorm:"column:sealed_secret_key;size:512;not null"`
	ApiKeyTail      string `gorm:"column:api_key_tail;size:8;not null"`
	// The tradable markets are recorded once when stored; Binance is never asked again on read.
	SpotTradingEnabled     bool      `gorm:"column:spot_trading_enabled;not null;default:false"`
	ContractTradingEnabled bool      `gorm:"column:contract_trading_enabled;not null;default:false"`
	CreatedAt              time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	// UpdatedAt is the configured time, and also the token that proves an auto-order switch was checked against this very key.
	UpdatedAt time.Time `gorm:"column:updated_at;type:timestamptz;not null"`

	// Owner cascades so a trading key never outlives its owner; it is never filled.
	Owner user.User `gorm:"foreignKey:UserID;constraint:fk_Users_binance_trading_key,OnDelete:CASCADE"`
}

func (binanceTradingKey BinanceTradingKey) TableName() string {
	return "BinanceTradingKeys"
}

func (binanceTradingKey BinanceTradingKey) ToDto() dto.BinanceTradingKeyDto {
	return dto.BinanceTradingKeyDto{
		Configured:      true,
		ApiKeyTail:      binanceTradingKey.ApiKeyTail,
		TradableMarkets: binanceTradingKey.tradableMarkets(),
		ConfiguredAt:    binanceTradingKey.UpdatedAt.UTC(),
	}
}

func (binanceTradingKey BinanceTradingKey) ToStatusDto() dto.BinanceTradingKeyStatusDto {
	return dto.BinanceTradingKeyStatusDto{
		Configured:      true,
		TradableMarkets: binanceTradingKey.tradableMarkets(),
		ConfiguredAt:    binanceTradingKey.UpdatedAt.UTC(),
	}
}

// tradableMarkets lists spot before contract so every reader sees one order.
func (binanceTradingKey BinanceTradingKey) tradableMarkets() []string {
	tradableMarkets := make([]string, 0, 2)
	if binanceTradingKey.SpotTradingEnabled {
		tradableMarkets = append(tradableMarkets, string(market.TradableMarketSpot))
	}
	if binanceTradingKey.ContractTradingEnabled {
		tradableMarkets = append(tradableMarkets, string(market.TradableMarketContract))
	}

	return tradableMarkets
}
