// Package tradingsymboltest holds what the tests of the features above tradingsymbol set up the same way. It is a folder
// of its own because the tests of tradingsymbol use testsupport, which may therefore not import tradingsymbol.
package tradingsymboltest

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// Unregistered answers every spot replay's market lookup with "not registered", which reads as the round-the-clock market every replay had before markets mattered to it.
func Unregistered(t *testing.T) tradingsymbol.ITradingSymbolRepository {
	t.Helper()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(gomock.NewController(t))
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{}, false, nil).AnyTimes()

	return tradingSymbolRepository
}
