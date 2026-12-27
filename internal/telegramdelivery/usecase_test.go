package telegramdelivery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// deliveryOwnerID is whoever every one of these acts as. It comes from the proof of
// identity in real use, never from a request body.
const deliveryOwnerID = uint(7)

// configuredAt is written out literally so assertions state the requirement rather than repeat
// arithmetic.
var configuredAt = time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC)

type telegramDeliveryUseCaseUnderTest struct {
	telegramDeliveryUseCase    *TelegramDeliveryUseCase
	telegramDeliveryRepository *MockTelegramDeliveryRepository
	secretSealProxy            *MockSecretSealProxy
	messageDeliveryProxy       *MockMessageDeliveryProxy
}

// newTelegramDeliveryUseCaseUnderTest wires the real domain service and models, mocking only
// the store, the lock and the message sender.
func newTelegramDeliveryUseCaseUnderTest(
	t *testing.T,
) telegramDeliveryUseCaseUnderTest {
	telegramDeliveryRepository := NewMockTelegramDeliveryRepository(t)
	secretSealProxy := NewMockSecretSealProxy(t)
	messageDeliveryProxy := NewMockMessageDeliveryProxy(t)

	return telegramDeliveryUseCaseUnderTest{
		telegramDeliveryUseCase: NewTelegramDeliveryUseCase(
			telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy),
		telegramDeliveryRepository: telegramDeliveryRepository,
		secretSealProxy:            secretSealProxy,
		messageDeliveryProxy:       messageDeliveryProxy,
	}
}

// aStoredDelivery is a setting as it comes back out of the store.
func aStoredDelivery() TelegramDelivery {
	return TelegramDelivery{
		ID:             1,
		UserID:         deliveryOwnerID,
		SealedBotToken: "the-sealed-token",
		BotTokenTail:   "1234",
		ChatID:         "987654",
		CreatedAt:      configuredAt,
		UpdatedAt:      configuredAt,
	}
}

func TestTelegramDeliveryUseCaseGetDeliverySetting(t *testing.T) {
	t.Run("a stored setting comes back without the token", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(aStoredDelivery(), nil).Once()

		deliveryDto, err := fixture.telegramDeliveryUseCase.GetDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.NoError(t, err)
		assert.True(t, deliveryDto.Configured)
		assert.Equal(t, "987654", deliveryDto.ChatID)
		assert.Equal(t, "1234", deliveryDto.BotTokenTail)
		assert.Equal(t, configuredAt, deliveryDto.ConfiguredAt)
	})

	// Reading a setting must never open the sealed token; the lock is not set up, so touching it
	// fails the test.
	t.Run("reading a setting never opens the token", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(aStoredDelivery(), nil).Once()

		_, err := fixture.telegramDeliveryUseCase.GetDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.NoError(t, err)
	})

	// Never having set one up is an ordinary state, not a failure.
	t.Run("having never set one up is not a failure", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(TelegramDelivery{}, ErrTelegramDeliveryNotConfigured).Once()

		deliveryDto, err := fixture.telegramDeliveryUseCase.GetDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.NoError(t, err)
		assert.False(t, deliveryDto.Configured)
		assert.Empty(t, deliveryDto.ChatID)
		assert.Empty(t, deliveryDto.BotTokenTail)
	})

	t.Run("storage being broken is reported as itself", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		storageFailure := errors.New("the database is not there")
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(TelegramDelivery{}, storageFailure).Once()

		_, err := fixture.telegramDeliveryUseCase.GetDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.ErrorIs(t, err, storageFailure)
		assert.NotErrorIs(t, err, ErrTelegramDeliveryNotConfigured)
	})
}

func TestTelegramDeliveryUseCaseSaveDeliverySetting(t *testing.T) {
	t.Run("the token is sealed before anything is written", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.secretSealProxy.EXPECT().
			Seal("123456:AAHqwertyuiop1234").
			Return("the-sealed-token", nil).Once()
		fixture.telegramDeliveryRepository.EXPECT().
			Upsert(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, delivery TelegramDelivery) (
				TelegramDelivery, error,
			) {
				assert.Equal(t, deliveryOwnerID, delivery.UserID)
				assert.Equal(t, "the-sealed-token", delivery.SealedBotToken)
				assert.Equal(t, "1234", delivery.BotTokenTail)
				assert.Equal(t, "987654", delivery.ChatID)
				assert.NotContains(t, delivery.SealedBotToken, "AAHqwertyuiop")

				delivery.UpdatedAt = configuredAt

				return delivery, nil
			}).Once()

		deliveryDto, err := fixture.telegramDeliveryUseCase.SaveDeliverySetting(
			context.Background(), deliveryOwnerID,
			TelegramDeliveryWriteDto{
				BotToken: "123456:AAHqwertyuiop1234",
				ChatID:   "987654",
			})

		require.NoError(t, err)
		assert.True(t, deliveryDto.Configured)
		assert.Equal(t, "1234", deliveryDto.BotTokenTail)
	})

	// Storing the token unsealed would work silently, so the refusal is the feature.
	t.Run("with nothing to lock the token, nothing is written at all", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.secretSealProxy.EXPECT().
			Seal(mock.Anything).
			Return("", domainerror.ErrSecretSealUnavailable).Once()

		_, err := fixture.telegramDeliveryUseCase.SaveDeliverySetting(
			context.Background(), deliveryOwnerID,
			TelegramDeliveryWriteDto{BotToken: "123456:AAH", ChatID: "987654"})

		// No Upsert is set up, so reaching the store fails the test.
		require.ErrorIs(t, err, domainerror.ErrSecretSealUnavailable)
	})

	t.Run("a half-given setting is refused before anything is locked", func(t *testing.T) {
		testCases := []struct {
			name            string
			botToken        string
			chatID          string
			expectedMessage string
		}{
			{name: "no token", botToken: "  ", chatID: "987654", expectedMessage: "必須給一組機器人金鑰"},
			{name: "no chat", botToken: "123456:AAH", chatID: "", expectedMessage: "必須給一個聊天室代號"},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newTelegramDeliveryUseCaseUnderTest(t)

				_, err := fixture.telegramDeliveryUseCase.SaveDeliverySetting(
					context.Background(), deliveryOwnerID,
					TelegramDeliveryWriteDto{
						BotToken: testCase.botToken,
						ChatID:   testCase.chatID,
					})

				// Neither the lock nor the store is set up, so touching either
				// fails the test.
				require.ErrorIs(t, err, ErrTelegramDeliveryValidation)
				assert.Contains(t, err.Error(), testCase.expectedMessage)
			})
		}
	})

	t.Run("a write that fails is reported", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		writeFailure := errors.New("the database is not there")
		fixture.secretSealProxy.EXPECT().Seal(mock.Anything).Return("the-sealed-token", nil).Once()
		fixture.telegramDeliveryRepository.EXPECT().
			Upsert(mock.Anything, mock.Anything).
			Return(TelegramDelivery{}, writeFailure).Once()

		_, err := fixture.telegramDeliveryUseCase.SaveDeliverySetting(
			context.Background(), deliveryOwnerID,
			TelegramDeliveryWriteDto{BotToken: "123456:AAH", ChatID: "987654"})

		require.ErrorIs(t, err, writeFailure)
	})
}

func TestTelegramDeliveryUseCaseRemoveDeliverySetting(t *testing.T) {
	t.Run("removing takes away this person's setting", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			DeleteByUser(mock.Anything, deliveryOwnerID).
			Return(nil).Once()

		err := fixture.telegramDeliveryUseCase.RemoveDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.NoError(t, err)
	})

	t.Run("a removal that fails is reported", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		deleteFailure := errors.New("the database is not there")
		fixture.telegramDeliveryRepository.EXPECT().
			DeleteByUser(mock.Anything, deliveryOwnerID).
			Return(deleteFailure).Once()

		err := fixture.telegramDeliveryUseCase.RemoveDeliverySetting(
			context.Background(), deliveryOwnerID)

		require.ErrorIs(t, err, deleteFailure)
	})
}

func TestTelegramDeliveryUseCaseSendTestMessage(t *testing.T) {
	t.Run("the message goes out as the stored bot into the stored chat", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(aStoredDelivery(), nil).Once()
		fixture.secretSealProxy.EXPECT().
			Unseal("the-sealed-token").
			Return("123456:AAHqwertyuiop1234", nil).Once()
		fixture.messageDeliveryProxy.EXPECT().
			Deliver(mock.Anything,
				MessageDeliveryCredentialVo{
					BotToken: "123456:AAHqwertyuiop1234",
					ChatID:   "987654",
				},
				"哈囉，這是一則測試").
			Return(DeliveryResultVo{}, nil).Once()

		result, err := fixture.telegramDeliveryUseCase.SendTestMessage(
			context.Background(), deliveryOwnerID,
			TestMessageDto{Message: "  哈囉，這是一則測試  "})

		require.NoError(t, err)
		assert.True(t, result.Delivered)
		assert.Empty(t, result.FailureReason)
	})

	// Every refusal is a result rather than an error: finding out is the test button working.
	t.Run("each refusal comes back as its own reason", func(t *testing.T) {
		testCases := []struct {
			name           string
			reason         DeliveryFailureReasonVo
			expectedReason string
		}{
			{name: "the token was rejected", reason: DeliveryFailureCredentialRejected, expectedReason: "credentialRejected"},
			{name: "the chat is unknown", reason: DeliveryFailureDestinationNotFound, expectedReason: "destinationNotFound"},
			{name: "nothing answered", reason: DeliveryFailureUnreachable, expectedReason: "unreachable"},
			{name: "the answer never came in time", reason: DeliveryFailureTimedOut, expectedReason: "timedOut"},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newTelegramDeliveryUseCaseUnderTest(t)
				fixture.telegramDeliveryRepository.EXPECT().
					FindOneByUser(mock.Anything, deliveryOwnerID).
					Return(aStoredDelivery(), nil).Once()
				fixture.secretSealProxy.EXPECT().
					Unseal(mock.Anything).
					Return("123456:AAH", nil).Once()
				fixture.messageDeliveryProxy.EXPECT().
					Deliver(mock.Anything, mock.Anything, mock.Anything).
					Return(DeliveryResultVo{FailureReason: testCase.reason}, nil).Once()

				result, err := fixture.telegramDeliveryUseCase.SendTestMessage(
					context.Background(), deliveryOwnerID, TestMessageDto{Message: "哈囉"})

				require.NoError(t, err, "對方拒絕不是這一次請求的失敗")
				assert.False(t, result.Delivered)
				assert.Equal(t, testCase.expectedReason, result.FailureReason)
			})
		}
	})

	t.Run("being told to slow down reads as nothing answered, sent at once and never queued", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).Return(aStoredDelivery(), nil).Once()
		fixture.secretSealProxy.EXPECT().Unseal(mock.Anything).Return("123456:AAH", nil).Once()
		fixture.messageDeliveryProxy.EXPECT().
			Deliver(mock.Anything, mock.Anything, mock.Anything).
			Return(DeliveryResultVo{FailureReason: DeliveryFailureUnreachable, RetryAfter: 7 * time.Second}, nil).Once()

		result, err := fixture.telegramDeliveryUseCase.SendTestMessage(
			context.Background(), deliveryOwnerID, TestMessageDto{Message: "哈囉"})

		require.NoError(t, err)
		assert.False(t, result.Delivered)
		assert.Equal(t, "unreachable", result.FailureReason)
	})

	t.Run("without a setting there is nothing to send with", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(TelegramDelivery{}, ErrTelegramDeliveryNotConfigured).Once()

		_, err := fixture.telegramDeliveryUseCase.SendTestMessage(
			context.Background(), deliveryOwnerID, TestMessageDto{Message: "哈囉"})

		require.ErrorIs(t, err, ErrTelegramDeliveryNotConfigured)
	})

	t.Run("a message that cannot be sent is refused before anything is read", func(t *testing.T) {
		testCases := []struct {
			name            string
			message         string
			expectedMessage string
		}{
			{name: "nothing but blanks", message: "   ", expectedMessage: "訊息不得為空白"},
			{
				name:            "one character over the maximum",
				message:         strings.Repeat("字", 4097),
				expectedMessage: "一則訊息上限為 4096 個字元",
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newTelegramDeliveryUseCaseUnderTest(t)

				_, err := fixture.telegramDeliveryUseCase.SendTestMessage(
					context.Background(), deliveryOwnerID,
					TestMessageDto{Message: testCase.message})

				// Nothing is set up, so reading the setting, opening the token or
				// sending anything fails the test.
				require.ErrorIs(t, err, ErrTelegramDeliveryValidation)
				assert.Contains(t, err.Error(), testCase.expectedMessage)
			})
		}
	})

	// An unopenable token is the system's problem; reporting it as rejected would send somebody to
	// replace a fine token.
	t.Run("a token that cannot be opened is not a rejected token", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(aStoredDelivery(), nil).Once()
		fixture.secretSealProxy.EXPECT().
			Unseal("the-sealed-token").
			Return("", domainerror.ErrSecretSealUnavailable).Once()

		result, err := fixture.telegramDeliveryUseCase.SendTestMessage(
			context.Background(), deliveryOwnerID, TestMessageDto{Message: "哈囉"})

		require.ErrorIs(t, err, domainerror.ErrSecretSealUnavailable)
		assert.Empty(t, result.FailureReason)
	})

	t.Run("the sending side failing is reported as an error", func(t *testing.T) {
		fixture := newTelegramDeliveryUseCaseUnderTest(t)
		deliverFailure := errors.New("build message request failed")
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, deliveryOwnerID).
			Return(aStoredDelivery(), nil).Once()
		fixture.secretSealProxy.EXPECT().Unseal(mock.Anything).Return("123456:AAH", nil).Once()
		fixture.messageDeliveryProxy.EXPECT().
			Deliver(mock.Anything, mock.Anything, mock.Anything).
			Return(DeliveryResultVo{FailureReason: DeliveryFailureUnreachable}, deliverFailure).Once()

		_, err := fixture.telegramDeliveryUseCase.SendTestMessage(
			context.Background(), deliveryOwnerID, TestMessageDto{Message: "哈囉"})

		require.ErrorIs(t, err, deliverFailure)
	})
}
