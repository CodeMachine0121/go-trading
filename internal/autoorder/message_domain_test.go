package autoorder

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The owner reads exactly these words.
func TestContractAutoOrderMessageDomain_TheMessageOfAnAutoOrder(t *testing.T) {
	testCases := []struct {
		name     string
		target   string
		change   func(order *ContractAutoOrder)
		expected []string
	}{
		{
			name: "a reverse partly filled, its stop missing", target: "short",
			change: func(order *ContractAutoOrder) {
				order.Outcome = string(ContractAutoOrderFilled)
				order.CloseDone, order.ClosedDirection = true, "long"
				order.ClosedQuantity, order.CloseAveragePrice = nullableFigure("0.003"), nullableFigure("84000")
				order.OpenDone, order.OpenedQuantity, order.OpenAveragePrice = true, nullableFigure("0.001"), nullableFigure("84980")
				order.EntryLimitPrice, order.EntryStatus = nullableFigure("84915"), string(ContractEntryPartiallyFilled)
				order.StopLossPrice, order.TakeProfitPrice = nullableFigure("86254.7"), nullableFigure("82430.6")
				order.TakeProfitPlaced = true
			},
			expected: []string{
				"⚠️ 止損沒有掛上，請立刻到幣安自己處理", "🤖【自動下單】合約突破", "BTCUSDT 永續合約｜反手做空", "✅ 平倉 0.003 @ 84000",
				"✅ 成交 0.001 @ 84980", "📌 參考價 85000｜限價 84915｜滑價 +0.024%", "🛡 止損 86254.7｜止盈 82430.6",
				"⚠️ 部分成交 0.001／0.002，其餘已撤單",
			},
		},
		{
			name: "a close whose open failed", target: "short",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderPartiallyDone), "已平倉，但做空沒開成：餘額不足"
				order.CloseDone, order.ClosedDirection = true, "long"
				order.ClosedQuantity, order.CloseAveragePrice = nullableFigure("0.003"), nullableFigure("84000")
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜平多", "✅ 平倉 0.003 @ 84000", "⚠️ 已平倉，但做空沒開成：餘額不足"},
		},
		{
			name: "nothing placed", target: "long",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderNotPlaced), "餘額不足"
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜做多", "❌ 餘額不足"},
		},
		{
			name: "a close that found nothing", target: "flat",
			change: func(order *ContractAutoOrder) {
				order.Outcome, order.Reason = string(ContractAutoOrderFilled), "幣安上已沒有這筆倉位（可能已觸發止損或止盈）"
				order.CloseDone, order.ClosePositionVanished = true, true
			},
			expected: []string{"🤖【自動下單】合約突破", "BTCUSDT 永續合約｜平倉", "ℹ️ 幣安上已沒有這筆倉位（可能已觸發止損或止盈）"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			order := anOpenableOrder(testCase.target)
			testCase.change(&order)

			text := NewContractAutoOrderMessageDomain("合約突破", "BTCUSDT", NewContractAutoOrderDomain(order)).Text()

			assert.Equal(t, strings.Join(testCase.expected, "\n"), text)
		})
	}
}
