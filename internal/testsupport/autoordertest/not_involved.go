// Package autoordertest holds what the tests of several features set up the same way about auto orders.
package autoordertest

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
)

// NotInvolved stands in where no auto order is queued: history reads find none, and queuing one fails the test.
func NotInvolved(t *testing.T) *mocks.MockIContractAutoOrderRepository {
	t.Helper()

	contractAutoOrderRepository := mocks.NewMockIContractAutoOrderRepository(gomock.NewController(t))
	contractAutoOrderRepository.EXPECT().FindByBotRunNumbers(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, nil).AnyTimes()

	return contractAutoOrderRepository
}
