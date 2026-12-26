package tradingstrategy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

var errBotStorageUnreachable = errors.New("bot storage unreachable")

func TestTradingStrategyApplicationInspectRewriteAnswersWithoutWriting(t *testing.T) {
	// Save is unstubbed: an inspection never writes.
	underTest := newTradingStrategyApplicationUnderTest(t)
	stored := storedTradingStrategy()
	stored.UpdatedAt = time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)
	underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).Return(stored, nil).AnyTimes()
	underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
	underTest.expectNoMarketplaceQuestion()
	underTest.expectFollowingBots(aBotFollowingTheRules("夜班", vo.StrategyBotRunning))
	writeDto := aTradingStrategyWrite()
	writeDto.ID = tradingStrategyID

	target, inspectError := underTest.tradingStrategyApplication.InspectTradingStrategyRewrite(
		t.Context(), tradingStrategyOwnerID, writeDto)

	// A running bot does not refuse an inspection; it is counted, and refused when the rewrite is carried out.
	require.NoError(t, inspectError)
	assert.Equal(t, tradingStrategyID, target.ID)
	assert.Equal(t, "黃金交叉", target.Name)
	assert.Equal(t, stored.UpdatedAt, target.UpdatedAt)
	assert.Equal(t, 1, target.BotReferenceCount)
}

func TestTradingStrategyApplicationInspectRewriteRefuses(t *testing.T) {
	testCases := []struct {
		name          string
		arrange       func(underTest tradingStrategyApplicationUnderTest)
		breakIt       func(writeName *string)
		expectedError error
	}{
		{
			name: "someone else's strategy, as missing",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				stored := storedTradingStrategy()
				stored.OwnerID = tradingStrategyOwnerID + 1
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).Return(stored, nil)
			},
			expectedError: tradingstrategy.ErrTradingStrategyNotFound,
		},
		{
			name: "a source naming a script it cannot see",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).
					Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(9))
			},
			expectedError: strategyscript.ErrStrategyScriptNotFound,
		},
		{
			name: "content the rules refuse",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
				underTest.expectNoMarketplaceQuestion()
			},
			breakIt:       func(writeName *string) { *writeName = "" },
			expectedError: tradingstrategy.ErrTradingStrategyValidation,
		},
		{
			name: "bots that cannot be read",
			arrange: func(underTest tradingStrategyApplicationUnderTest) {
				underTest.tradingStrategyRepository.EXPECT().FindOne(gomock.Any(), tradingStrategyID).
					Return(storedTradingStrategy(), nil).AnyTimes()
				underTest.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(9)).Return(aScriptOwnedByTheCaller(9), nil)
				underTest.expectNoMarketplaceQuestion()
				underTest.strategyBotRepository.EXPECT().FindAllByTradingStrategy(gomock.Any(), tradingStrategyID).
					Return(nil, errBotStorageUnreachable)
			},
			expectedError: errBotStorageUnreachable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newTradingStrategyApplicationUnderTest(t)
			testCase.arrange(underTest)
			writeDto := aTradingStrategyWrite()
			writeDto.ID = tradingStrategyID
			if testCase.breakIt != nil {
				testCase.breakIt(&writeDto.Name)
			}

			_, inspectError := underTest.tradingStrategyApplication.InspectTradingStrategyRewrite(
				t.Context(), tradingStrategyOwnerID, writeDto)

			require.ErrorIs(t, inspectError, testCase.expectedError)
		})
	}
}
