package application_test

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// noOrderFlowService is for tests whose scripts declare no order flow price step: its trade history and clock have no expectations, so any attempt to gather order flow fails the test.
func noOrderFlowService(t *testing.T) *contractorderflow.ContractOrderFlowService {
	t.Helper()

	controller := gomock.NewController(t)

	return contractorderflow.NewContractOrderFlowService(
		contractorderflow.NewMockContractTradeHistoryProxy(controller),
		testsupport.NeverReadsTime(t),
		contractorderflow.NewContractOrderFlowMemory(1<<20))
}
