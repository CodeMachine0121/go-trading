package postgres

import (
	"context"

	"gorm.io/gorm"
)

type TransactionRepository struct {
	database *gorm.DB
}

func NewTransactionRepository(database *gorm.DB) *TransactionRepository {
	return &TransactionRepository{database: database}
}

// Atomically joins a transaction already in the context rather than nesting, so the outermost caller decides what
// commits.
func (r *TransactionRepository) Atomically(
	ctx context.Context, work func(ctx context.Context) error,
) error {
	if _, isInsideTransaction := ctx.Value(transactionContextKey{}).(*gorm.DB); isInsideTransaction {
		return work(ctx)
	}

	return r.database.WithContext(ctx).Transaction(
		func(transaction *gorm.DB) error {
			return work(context.WithValue(ctx, transactionContextKey{}, transaction))
		})
}
