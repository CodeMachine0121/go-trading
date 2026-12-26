package autoorder

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
)

// orderRun is one replica's hold on one order while it carries it out: the order, what it reads to decide, and what it has learnt along the way. It holds no business rule; those stay on ContractAutoOrderDomain.
type orderRun struct {
	order         ContractAutoOrderDomain
	position      AutoOrderPositionVo
	bot           AutoOrderBotVo
	credential    binancetradingkey.TradingKeyCredentialVo
	hasCredential bool
	// unsealable is a stored key this system could not open, which no retry fixes.
	unsealable     bool
	tickSize       decimal.Decimal
	accountChecked bool
}
