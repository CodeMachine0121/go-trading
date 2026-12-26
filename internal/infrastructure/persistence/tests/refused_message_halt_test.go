package persistence_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// The owner has no delivery setting, so the queued message is refused for good and its bot is to be halted.
func TestARefusedMessageHaltsItsBotWhollyOrNotAtAll(t *testing.T) {
	testCases := []struct {
		name                  string
		watchedSymbolsWritten bool
		expectedRunState      strategybot.StrategyBotRunStateVo
		expectedHaltReason    strategybot.StrategyBotHaltReasonVo
		expectedNextRunAt     time.Time
		expectedStatus        pendingmessage.PendingMessageStatusVo
	}{
		{
			name: "the halt is written", watchedSymbolsWritten: true,
			expectedRunState: strategybot.StrategyBotStopped, expectedHaltReason: strategybot.StrategyBotHaltDeliveryNotConfigured,
			expectedNextRunAt: queuedAt, expectedStatus: pendingmessage.PendingMessageAbandoned,
		},
		{
			name: "a failure halfway leaves the bot running and the message unsettled", watchedSymbolsWritten: false,
			expectedRunState: strategybot.StrategyBotRunning, expectedHaltReason: strategybot.StrategyBotHaltNone,
			expectedNextRunAt: queuedAt.Add(time.Hour), expectedStatus: pendingmessage.PendingMessageSending,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testBed := newPendingMessageTestBed(t)
			require.NoError(t, testBed.database.Model(&strategybot.StrategyBot{ID: testBed.botID}).UpdateColumns(
				strategybot.StrategyBot{RunState: string(strategybot.StrategyBotRunning), NextRunAt: queuedAt.Add(time.Hour)}).Error)
			require.NoError(t, testBed.repository.Enqueue(t.Context(), testBed.aRoundMessage(queuedAt, "Run 52")))
			if !testCase.watchedSymbolsWritten {
				require.NoError(t, testBed.database.Callback().Update().Before("gorm:update").
					Register("refuse_watched_symbols", func(update *gorm.DB) {
						if update.Statement.Table == (strategybot.StrategyBotWatchedSymbol{}).TableName() {
							_ = update.AddError(errors.New("the watched symbols cannot be written"))
						}
					}))
			}
			now := func() time.Time { return queuedAt }
			strategyBotRepository := persistence.NewStrategyBotRepository(testBed.database)
			transactionRepository := persistence.NewTransactionRepository(testBed.database)
			strategyBotService := service.NewStrategyBotService(strategyBotRepository, nil, nil, nil, nil, nil, nil, transactionRepository, now)
			pendingMessageService := pendingmessage.NewPendingMessageService(
				testBed.repository, strategyBotService, strategyBotService,
				telegramdelivery.NewTelegramDeliveryService(persistence.NewTelegramDeliveryRepository(testBed.database), nil, nil),
				now, "replica-a", time.Minute, 1)

			_, dispatchError := pendingMessageService.DispatchPendingMessages(t.Context())

			require.NoError(t, dispatchError)
			stored, findError := strategyBotRepository.FindOne(t.Context(), testBed.botID)
			require.NoError(t, findError)
			assert.Equal(t, string(testCase.expectedRunState), stored.RunState)
			assert.Equal(t, string(testCase.expectedHaltReason), stored.HaltReason)
			assert.True(t, testCase.expectedNextRunAt.Equal(stored.NextRunAt))
			messages := testBed.storedMessages(t)
			require.Len(t, messages, 1)
			assert.Equal(t, string(testCase.expectedStatus), messages[0].Status)
		})
	}
}
