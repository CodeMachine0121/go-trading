// Package autoordertest holds what the tests of several features set up the same way about auto orders.
package autoordertest

import (
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
)

// NotInvolved stands in where no auto order is queued: history reads find none, and queuing one fails the test.
func NotInvolved(t *testing.T) *autoorder.MockContractAutoOrderRepository {
	t.Helper()

	contractAutoOrderRepository := autoorder.NewMockContractAutoOrderRepository(t)
	contractAutoOrderRepository.EXPECT().ListByBotRunNumbers(mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil).Maybe()

	return contractAutoOrderRepository
}
