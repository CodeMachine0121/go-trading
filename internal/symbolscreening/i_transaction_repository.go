package symbolscreening

import "context"

//go:generate go tool mockgen -source=i_transaction_repository.go -destination=i_transaction_repository_mock.go -package=symbolscreening -self_package=github.com/CodeMachine0121/go-trading/internal/symbolscreening -mock_names=ITransactionRepository=MockTransactionRepository

// ITransactionRepository makes writes to several repositories land together or not at all; the work receives a context that carries the transaction, and only repositories reading it take part.
type ITransactionRepository interface {
	// Atomically runs work in one transaction, rolled back when work returns an error; inside another, it joins that one.
	Atomically(executionContext context.Context, work func(transactionContext context.Context) error) error
}
