package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

type TradingStrategyRepository struct {
	database *gorm.DB
}

func NewTradingStrategyRepository(database *gorm.DB) *TradingStrategyRepository {
	return &TradingStrategyRepository{database: database}
}

// Save replaces the strategy and all its children in one transaction, clearing and rewriting children rather than diffing.
func (tradingStrategyRepository *TradingStrategyRepository) Save(
	executionContext context.Context, tradingStrategy tradingstrategy.TradingStrategy,
) (tradingstrategy.TradingStrategy, error) {
	savedTradingStrategy := tradingStrategy

	transactionError := tradingStrategyRepository.database.WithContext(executionContext).Transaction(
		func(transaction *gorm.DB) error {
			// The row is written first without associations because children need its identifier.
			tradingStrategyRow := tradingStrategy
			tradingStrategyRow.SignalSources = nil
			tradingStrategyRow.ConditionNodes = nil

			if tradingStrategyRow.ID == 0 {
				if createError := transaction.Omit(clause.Associations).
					Create(&tradingStrategyRow).Error; createError != nil {
					return createError
				}
			} else {
				// Named columns keep owner, creation time and market data kind immutable.
				updates := transaction.Model(&tradingstrategy.TradingStrategy{}).
					Where(clause.Eq{Column: "id", Value: tradingStrategyRow.ID}).
					Select("name").
					Updates(tradingstrategy.TradingStrategy{Name: tradingStrategyRow.Name})
				if updates.Error != nil {
					return updates.Error
				}

				if deleteError := transaction.
					Where(clause.Eq{Column: "trading_strategy_id", Value: tradingStrategyRow.ID}).
					Delete(&tradingstrategy.TradingStrategySignalSource{}).Error; deleteError != nil {
					return deleteError
				}

				// Deleting the roots cascades to their descendants.
				if deleteError := transaction.
					Where(clause.Eq{Column: "trading_strategy_id", Value: tradingStrategyRow.ID}).
					Delete(&tradingstrategy.TradingStrategyConditionNode{}).Error; deleteError != nil {
					return deleteError
				}
			}

			for index := range tradingStrategy.SignalSources {
				signalSource := tradingStrategy.SignalSources[index]
				signalSource.ID = 0
				signalSource.TradingStrategyID = tradingStrategyRow.ID
				for valueIndex := range signalSource.ParameterValues {
					signalSource.ParameterValues[valueIndex].ID = 0
					signalSource.ParameterValues[valueIndex].TradingStrategySignalSourceID = 0
				}

				if createError := transaction.Create(&signalSource).Error; createError != nil {
					return createError
				}
			}

			for index := range tradingStrategy.ConditionNodes {
				if writeError := tradingStrategyRepository.writeConditionSubtree(
					transaction, tradingStrategyRow.ID, nil,
					tradingStrategy.ConditionNodes[index]); writeError != nil {
					return writeError
				}
			}

			savedTradingStrategy = tradingStrategyRow

			return nil
		})
	if transactionError != nil {
		return tradingstrategy.TradingStrategy{}, tradingStrategyRepository.writeFailureOf(
			transactionError, tradingStrategy.Name)
	}

	return tradingStrategyRepository.FindOne(executionContext, savedTradingStrategy.ID)
}

// writeConditionSubtree writes nodes recursively, giving each child its parent's new identifier, rather than trusting ORM nested association writes.
func (tradingStrategyRepository *TradingStrategyRepository) writeConditionSubtree(
	transaction *gorm.DB, tradingStrategyID uint, parentID *uint,
	node tradingstrategy.TradingStrategyConditionNode,
) error {
	children := node.Children

	nodeRow := node
	nodeRow.ID = 0
	nodeRow.TradingStrategyID = tradingStrategyID
	nodeRow.ParentID = parentID
	nodeRow.Children = nil
	nodeRow.Parent = nil

	if createError := transaction.Omit(clause.Associations).Create(&nodeRow).Error; createError != nil {
		return createError
	}

	for index := range children {
		if writeError := tradingStrategyRepository.writeConditionSubtree(
			transaction, tradingStrategyID, &nodeRow.ID, children[index]); writeError != nil {
			return writeError
		}
	}

	return nil
}

const TradingStrategyNameIndex = "idx_trading_strategies_owner_name"

// writeFailureOf maps a broken name index to a name conflict; anything else stays a fault.
func (tradingStrategyRepository *TradingStrategyRepository) writeFailureOf(
	writeError error, name string,
) error {
	postgresError, isPostgresError := errors.AsType[*pgconn.PgError](writeError)
	if isPostgresError &&
		postgresError.Code == uniqueViolationCode &&
		postgresError.ConstraintName == TradingStrategyNameIndex {
		return fmt.Errorf(
			"%w: 交易策略名稱「%s」已被使用", tradingstrategy.ErrTradingStrategyNameConflict, name)
	}

	return fmt.Errorf("save trading strategy: %w", writeError)
}

func (tradingStrategyRepository *TradingStrategyRepository) FindOne(
	executionContext context.Context, id uint,
) (tradingstrategy.TradingStrategy, error) {
	tradingStrategy := tradingstrategy.TradingStrategy{}

	// A string condition is used because GORM drops zero-valued struct fields, which would match any row.
	result := tradingStrategyRepository.database.WithContext(executionContext).
		Preload("SignalSources.ParameterValues").
		Preload("SignalSources").
		Preload("ConditionNodes").
		Where(clause.Eq{Column: "id", Value: id}).
		First(&tradingStrategy)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(id)
	}
	if result.Error != nil {
		return tradingstrategy.TradingStrategy{}, fmt.Errorf("find trading strategy: %w", result.Error)
	}

	return tradingStrategy, nil
}

func (tradingStrategyRepository *TradingStrategyRepository) FindAllByOwner(
	executionContext context.Context, ownerID uint,
) ([]tradingstrategy.TradingStrategy, error) {
	tradingStrategies := []tradingstrategy.TradingStrategy{}

	result := tradingStrategyRepository.database.WithContext(executionContext).
		Preload("SignalSources.ParameterValues").
		Preload("SignalSources").
		Preload("ConditionNodes").
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Order("name ASC").
		Find(&tradingStrategies)
	if result.Error != nil {
		return nil, fmt.Errorf("list trading strategies: %w", result.Error)
	}

	return tradingStrategies, nil
}

// Delete removes the strategy; its sources and condition nodes cascade.
func (tradingStrategyRepository *TradingStrategyRepository) Delete(
	executionContext context.Context, id uint,
) error {
	result := tradingStrategyRepository.database.WithContext(executionContext).
		Where(clause.Eq{Column: "id", Value: id}).
		Delete(&tradingstrategy.TradingStrategy{})
	if result.Error != nil {
		return fmt.Errorf("delete trading strategy: %w", result.Error)
	}

	return nil
}

// FindNamesByStrategyScript reaches the strategies through their signal sources, which is where a script is named.
func (tradingStrategyRepository *TradingStrategyRepository) FindNamesByStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	database := tradingStrategyRepository.database.WithContext(executionContext)

	tradingStrategyIDs := []uint{}
	pluckResult := database.
		Model(&tradingstrategy.TradingStrategySignalSource{}).
		Where(clause.Eq{Column: "strategy_id", Value: strategyScriptID}).
		Distinct().
		Pluck("trading_strategy_id", &tradingStrategyIDs)
	if pluckResult.Error != nil {
		return nil, fmt.Errorf("find trading strategies naming strategy script: %w", pluckResult.Error)
	}

	names := []string{}
	if len(tradingStrategyIDs) == 0 {
		return names, nil
	}

	// The ORM's IN clause only takes untyped values.
	values := make([]any, 0, len(tradingStrategyIDs))
	for _, tradingStrategyID := range tradingStrategyIDs {
		values = append(values, tradingStrategyID)
	}

	nameResult := database.
		Model(&tradingstrategy.TradingStrategy{}).
		Where(clause.IN{Column: clause.Column{Name: "id"}, Values: values}).
		Order("name ASC").
		Pluck("name", &names)
	if nameResult.Error != nil {
		return nil, fmt.Errorf("name trading strategies naming strategy script: %w", nameResult.Error)
	}

	return names, nil
}

func (tradingStrategyRepository *TradingStrategyRepository) FindSummariesByOwnerAndIDs(
	executionContext context.Context, ownerID uint, ids []uint,
) ([]tradingstrategy.TradingStrategy, error) {
	tradingStrategies := []tradingstrategy.TradingStrategy{}
	if len(ids) == 0 {
		return tradingStrategies, nil
	}

	requestedIDs := make([]any, 0, len(ids))
	for _, id := range ids {
		requestedIDs = append(requestedIDs, id)
	}

	result := tradingStrategyRepository.database.WithContext(executionContext).
		Select("id", "owner_id", "name", "market_data_kind").
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Where(clause.IN{Column: clause.Column{Name: "id"}, Values: requestedIDs}).
		Order("id ASC").
		Find(&tradingStrategies)
	if result.Error != nil {
		return nil, fmt.Errorf("find trading strategy summaries: %w", result.Error)
	}

	return tradingStrategies, nil
}
