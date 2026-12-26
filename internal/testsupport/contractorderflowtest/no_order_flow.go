// Package contractorderflowtest holds what the tests of the features above contractorderflow set up the same way.
package contractorderflowtest

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractorderflow"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

// NoOrderFlow is for tests whose scripts declare no order flow price step: its trade history expects no call and nothing
// may read its time, so any attempt to gather order flow fails the test.
func NoOrderFlow(t *testing.T) *contractorderflow.ContractOrderFlowService {
	t.Helper()

	return contractorderflow.NewContractOrderFlowService(
		contractorderflow.NewMockContractTradeHistoryProxy(gomock.NewController(t)),
		testsupport.NeverReadsTime(t),
		contractorderflow.NewContractOrderFlowMemory(1<<20))
}
