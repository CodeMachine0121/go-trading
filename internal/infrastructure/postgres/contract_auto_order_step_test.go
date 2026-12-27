package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

// The owner has no trading key, so the close is settled without asking the venue; its order and its message are written together.
func TestAnAutoOrdersEndingIsWrittenWhollyOrNotAtAll(t *testing.T) {
	testCases := []struct {
		name             string
		refusedTable     string
		expectedCount    int
		expectedStatus   autoorder.ContractAutoOrderStatusVo
		expectedMessages int
	}{
		{name: "everything is written", expectedCount: 1, expectedStatus: autoorder.ContractAutoOrderSettled, expectedMessages: 1},
		{name: "a message that cannot be queued leaves the order unsettled", refusedTable: pendingmessage.PendingMessage{}.TableName(),
			expectedStatus: autoorder.ContractAutoOrderExecuting},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTradingKeyTestDatabase(t)
			botID := aSwitchedOnBot(t, database, botRowOwnerID, "合約突破", string(market.MarketDataKindContractKCandle))
			require.NoError(t, database.WithContext(t.Context()).Create(
				&strategybot.StrategyBotWatchedSymbol{StrategyBotID: botID, Symbol: "BTCUSDT"}).Error)
			botRepository, orderRepository := NewStrategyBotRepository(database), NewContractAutoOrderRepository(database)
			held := autoorder.AutoOrderPositionVo{
				Direction: position.TargetPositionLong, Quantity: decimal.RequireFromString("0.002"), StopLossClientID: "gt-ao-30-sl",
			}
			require.NoError(t, botRepository.UpdateAutoOrderPosition(t.Context(), botID, "BTCUSDT", held))
			require.NoError(t, orderRepository.Enqueue(t.Context(), autoorder.ContractAutoOrder{
				StrategyBotID: botID, RoundDueAt: autoOrderQueuedAt, RunNumber: 52, OwnerUserID: botRowOwnerID, Symbol: "BTCUSDT",
				TargetPosition: "flat", Leverage: decimal.NewFromInt(3), Status: string(autoorder.ContractAutoOrderReady),
				NextAttemptAt: autoOrderQueuedAt, ExpiresAt: autoOrderQueuedAt.Add(2 * time.Minute), CreatedAt: autoOrderQueuedAt,
			}))
			if testCase.refusedTable != "" {
				require.NoError(t, database.Callback().Create().Before("gorm:create").Register("refuse_table", func(create *gorm.DB) {
					if create.Statement.Table == testCase.refusedTable {
						_ = create.AddError(errors.New("this table cannot be written"))
					}
				}))
			}
			controller := gomock.NewController(t)
			now := func() time.Time { return autoOrderQueuedAt.Add(10 * time.Second) }
			bots := strategybot.NewStrategyBotService(botRepository, nil, nil, nil, nil, nil, nil, NewTransactionRepository(database), now)
			// No expectation on the venue: nothing may be asked without a key.
			autoOrders := autoorder.NewContractAutoOrderService(orderRepository, bots, botRepository, botRepository,
				NewBinanceTradingKeyRepository(database), NewContractTradingSymbolRepository(database), NewPendingMessageRepository(database),
				NewTransactionRepository(database), nil, autoorder.NewMockContractOrderProxy(controller), nil,
				now, "replica-a", time.Minute, 1)

			settledCount, executeError := autoOrders.ExecuteDueAutoOrders(t.Context())

			require.NoError(t, executeError)
			assert.Equal(t, testCase.expectedCount, settledCount)
			orders := []autoorder.ContractAutoOrder{}
			require.NoError(t, database.WithContext(t.Context()).Find(&orders).Error)
			require.Len(t, orders, 1)
			assert.Equal(t, string(testCase.expectedStatus), orders[0].Status)
			messages := []pendingmessage.PendingMessage{}
			require.NoError(t, database.WithContext(t.Context()).Find(&messages).Error)
			assert.Len(t, messages, testCase.expectedMessages)
			bot, readError := bots.ReadAutoOrderBot(t.Context(), botID, "BTCUSDT")
			require.NoError(t, readError)
			assert.True(t, bot.Position.Quantity.Equal(held.Quantity))
			assert.Equal(t, "gt-ao-30-sl", bot.Position.StopLossClientID)
		})
	}
}
