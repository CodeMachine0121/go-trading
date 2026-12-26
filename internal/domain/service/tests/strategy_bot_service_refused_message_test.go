package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
)

func TestHaltForRefusedMessageLeavesTheBotRunningForAReasonThatHaltsNothing(t *testing.T) {
	testCases := []struct {
		name    string
		refusal pendingmessage.PendingMessageAbandonReasonVo
	}{
		{name: "an expired message was never refused", refusal: pendingmessage.PendingMessageAbandonedExpired},
		{name: "a reason nobody knows", refusal: "somethingNew"},
		{name: "no reason at all", refusal: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			controller := gomock.NewController(t)
			transactionRepository := strategybot.NewMockTransactionRepository(controller)
			transactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
				DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
					return work(executionContext)
				})
			strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
			strategyBotRepository.EXPECT().FindOneLocked(gomock.Any(), uint(3)).
				Return(entities.StrategyBot{ID: 3, RunState: string(vo.StrategyBotRunning)}, nil)
			strategyBotRepository.EXPECT().UpdateRunState(gomock.Any(), gomock.Any()).Times(0)
			strategyBotService := service.NewStrategyBotService(
				strategyBotRepository, nil, nil, nil, nil, nil, nil, transactionRepository, nil)

			haltError := strategyBotService.HaltForRefusedMessage(
				context.Background(), 3, testCase.refusal, time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC))

			assert.ErrorIs(t, haltError, domains.ErrStrategyBotHaltReasonUnknown)
		})
	}
}
