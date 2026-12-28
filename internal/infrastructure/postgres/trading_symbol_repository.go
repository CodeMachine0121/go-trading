package postgres

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type TradingSymbolRepository struct {
	database *gorm.DB
}

func NewTradingSymbolRepository(database *gorm.DB) *TradingSymbolRepository {
	return &TradingSymbolRepository{database: database}
}

func (r *TradingSymbolRepository) List(
	ctx context.Context,
) ([]tradingsymbol.TradingSymbol, error) {
	tradingSymbols := make([]tradingsymbol.TradingSymbol, 0)

	result := r.database.WithContext(ctx).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
		Find(&tradingSymbols)
	if result.Error != nil {
		return nil, fmt.Errorf("find trading symbols: %w", result.Error)
	}

	return tradingSymbols, nil
}

// ListWatched orders by registration time with name as tiebreak, since older rows share a zero registration time.
func (r *TradingSymbolRepository) ListWatched(
	ctx context.Context,
) ([]tradingsymbol.TradingSymbol, error) {
	watchedSymbols := make([]tradingsymbol.TradingSymbol, 0)

	result := r.database.WithContext(ctx).
		Where(&tradingsymbol.TradingSymbol{IsWatched: true}, "IsWatched").
		Order(clause.OrderByColumn{Column: clause.Column{Name: "registered_at"}}).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "symbol"}}).
		Find(&watchedSymbols)
	if result.Error != nil {
		return nil, fmt.Errorf("find watched trading symbols: %w", result.Error)
	}

	return watchedSymbols, nil
}

func (r *TradingSymbolRepository) FindBySymbol(
	ctx context.Context, symbol string,
) (tradingsymbol.TradingSymbol, bool, error) {
	tradingSymbol := tradingsymbol.TradingSymbol{}

	result := r.database.WithContext(ctx).
		Where(&tradingsymbol.TradingSymbol{Symbol: symbol}).
		Take(&tradingSymbol)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return tradingsymbol.TradingSymbol{}, false, nil
	}
	if result.Error != nil {
		return tradingsymbol.TradingSymbol{}, false, fmt.Errorf("find trading symbol: %w", result.Error)
	}

	return tradingSymbol, true, nil
}

// Save upserts by name so registering the same market twice leaves one row.
func (r *TradingSymbolRepository) Save(
	ctx context.Context, tradingSymbol tradingsymbol.TradingSymbol,
) error {
	result := r.database.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "symbol"}},
			UpdateAll: true,
		}).
		Create(&tradingSymbol)
	if result.Error != nil {
		return fmt.Errorf("save trading symbol: %w", result.Error)
	}

	return nil
}

// RegisterAll skips conflicts to tolerate racing migrations; callers still filter out existing symbols first.
func (r *TradingSymbolRepository) RegisterAll(
	ctx context.Context, tradingSymbols []tradingsymbol.TradingSymbol,
) error {
	if len(tradingSymbols) == 0 {
		return nil
	}

	result := r.database.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&tradingSymbols)
	if result.Error != nil {
		return fmt.Errorf("register trading symbols: %w", result.Error)
	}

	return nil
}
