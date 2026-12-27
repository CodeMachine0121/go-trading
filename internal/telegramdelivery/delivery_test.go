package telegramdelivery

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

type telegramDeliveryRouterUnderTest struct {
	engine                     *gin.Engine
	telegramDeliveryRepository *MockTelegramDeliveryRepository
	secretSealProxy            *MockSecretSealProxy
	messageDeliveryProxy       *MockMessageDeliveryProxy
}

func newTelegramDeliveryRouterUnderTest(t *testing.T) telegramDeliveryRouterUnderTest {
	gin.SetMode(gin.TestMode)
	telegramDeliveryRepository := NewMockTelegramDeliveryRepository(t)
	secretSealProxy := NewMockSecretSealProxy(t)
	messageDeliveryProxy := NewMockMessageDeliveryProxy(t)

	telegramDeliveryHandler := NewTelegramDeliveryHandler(
		NewTelegramDeliveryUseCase(
			telegramDeliveryRepository, secretSealProxy, messageDeliveryProxy))

	// The real auth middleware is mounted as in production, since whose setting it is comes from the proof, not the body.
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)

	engine := gin.New()
	engine.GET("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryHandler.GetDeliverySetting)
	engine.PUT("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryHandler.SaveDeliverySetting)
	engine.DELETE("/users/me/telegram-delivery",
		requiresSignIn, telegramDeliveryHandler.RemoveDeliverySetting)
	engine.POST("/users/me/telegram-delivery/test-message",
		requiresSignIn, telegramDeliveryHandler.SendTestMessage)

	return telegramDeliveryRouterUnderTest{
		engine:                     engine,
		telegramDeliveryRepository: telegramDeliveryRepository,
		secretSealProxy:            secretSealProxy,
		messageDeliveryProxy:       messageDeliveryProxy,
	}
}

// send makes a signed-in request unless signedIn is false.
func (fixture telegramDeliveryRouterUnderTest) send(
	method string, path string, body string, signedIn bool,
) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}

	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	if signedIn {
		request.Header.Set("Authorization", testsupport.SignedInProof)
	}
	response := httptest.NewRecorder()
	fixture.engine.ServeHTTP(response, request)

	return response
}

func aStoredDeliveryFor(userID uint) TelegramDelivery {
	return TelegramDelivery{
		ID:             1,
		UserID:         userID,
		SealedBotToken: "the-sealed-token",
		BotTokenTail:   "1234",
		ChatID:         "987654",
		UpdatedAt:      time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC),
	}
}

func TestTelegramDeliveryRouterGetDeliverySetting(t *testing.T) {
	t.Run("a stored setting answers with the tail and never the token", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(aStoredDeliveryFor(testsupport.SignedInViewerID), nil).Once()

		response := fixture.send(http.MethodGet, "/users/me/telegram-delivery", "", true)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"botTokenTail":"1234"`)
		assert.Contains(t, response.Body.String(), `"chatId":"987654"`)
		assert.NotContains(t, response.Body.String(), "the-sealed-token")
	})

	// Not 404: having no setting is the resource's ordinary state, not a missing resource.
	t.Run("having never set one up answers with a setting that says so", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(TelegramDelivery{}, ErrTelegramDeliveryNotConfigured).Once()

		response := fixture.send(http.MethodGet, "/users/me/telegram-delivery", "", true)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"configured":false`)
	})

	// Storage being unreachable must not read as "not set up", or someone would re-paste a token that is already stored.
	t.Run("storage failing is reported as the system's problem", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(TelegramDelivery{}, errors.New("the database is not there")).Once()

		response := fixture.send(http.MethodGet, "/users/me/telegram-delivery", "", true)

		require.Equal(t, http.StatusBadGateway, response.Code)
		assert.NotContains(t, response.Body.String(), `"configured":false`)
	})

	t.Run("without a proof of identity the handler never runs", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodGet, "/users/me/telegram-delivery", "", false)

		assert.Equal(t, http.StatusUnauthorized, response.Code)
	})
}

func TestTelegramDeliveryRouterSaveDeliverySetting(t *testing.T) {
	t.Run("a stored setting answers with what may be shown again", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.secretSealProxy.EXPECT().
			Seal("123456:AAHqwertyuiop1234").
			Return("the-sealed-token", nil).Once()
		fixture.telegramDeliveryRepository.EXPECT().
			Upsert(mock.Anything, mock.Anything).
			Return(aStoredDeliveryFor(testsupport.SignedInViewerID), nil).Once()

		response := fixture.send(http.MethodPut, "/users/me/telegram-delivery",
			`{"botToken":"123456:AAHqwertyuiop1234","chatId":"987654"}`, true)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"botTokenTail":"1234"`)
		assert.NotContains(t, response.Body.String(), "AAHqwertyuiop")
	})

	t.Run("a half-given setting is a bad request", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodPut, "/users/me/telegram-delivery",
			`{"botToken":"  ","chatId":"987654"}`, true)

		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "必須給一組機器人金鑰")
	})

	// The token was fine; saying otherwise would have them generating new ones.
	t.Run("nothing to lock the token with is the system being unavailable", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.secretSealProxy.EXPECT().
			Seal(mock.Anything).
			Return("", domainerror.ErrSecretSealUnavailable).Once()

		response := fixture.send(http.MethodPut, "/users/me/telegram-delivery",
			`{"botToken":"123456:AAH","chatId":"987654"}`, true)

		require.Equal(t, http.StatusServiceUnavailable, response.Code)
		assert.Contains(t, response.Body.String(), "無法安全保存")
	})

	t.Run("a body that is not readable is a bad request", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodPut, "/users/me/telegram-delivery", `{`, true)

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("storage failing is reported as the system's problem", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.secretSealProxy.EXPECT().Seal(mock.Anything).Return("the-sealed-token", nil).Once()
		fixture.telegramDeliveryRepository.EXPECT().
			Upsert(mock.Anything, mock.Anything).
			Return(TelegramDelivery{}, errors.New("the database is not there")).Once()

		response := fixture.send(http.MethodPut, "/users/me/telegram-delivery",
			`{"botToken":"123456:AAH","chatId":"987654"}`, true)

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})
}

func TestTelegramDeliveryRouterRemoveDeliverySetting(t *testing.T) {
	// 204 either way: the system can no longer reach them regardless.
	t.Run("removing answers with no content, with or without a setting", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			DeleteByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(nil).Once()

		response := fixture.send(http.MethodDelete, "/users/me/telegram-delivery", "", true)

		require.Equal(t, http.StatusNoContent, response.Code)
		assert.Empty(t, response.Body.String())
	})

	t.Run("storage failing is reported as the system's problem", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			DeleteByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(errors.New("the database is not there")).Once()

		response := fixture.send(http.MethodDelete, "/users/me/telegram-delivery", "", true)

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})
}

func TestTelegramDeliveryRouterSendTestMessage(t *testing.T) {
	// expectStoredSettingOpened stubs everything sending touches, for tests about the answer.
	expectStoredSettingOpened := func(fixture telegramDeliveryRouterUnderTest) {
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(aStoredDeliveryFor(testsupport.SignedInViewerID), nil).Once()
		fixture.secretSealProxy.EXPECT().
			Unseal("the-sealed-token").
			Return("123456:AAHqwertyuiop1234", nil).Once()
	}

	t.Run("a message that went through says so", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		expectStoredSettingOpened(fixture)
		fixture.messageDeliveryProxy.EXPECT().
			Deliver(mock.Anything, mock.Anything, "哈囉").
			Return(DeliveryResultVo{}, nil).Once()

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, true)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"delivered":true`)
		assert.NotContains(t, response.Body.String(), "failureReason")
	})

	// A refusal still answers 200 since the attempt was made; the reason is a named value because four reasons have no four status codes.
	t.Run("a refusal answers with which of the four it was", func(t *testing.T) {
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
				fixture := newTelegramDeliveryRouterUnderTest(t)
				expectStoredSettingOpened(fixture)
				fixture.messageDeliveryProxy.EXPECT().
					Deliver(mock.Anything, mock.Anything, mock.Anything).
					Return(DeliveryResultVo{FailureReason: testCase.reason}, nil).Once()

				response := fixture.send(http.MethodPost,
					"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, true)

				require.Equal(t, http.StatusOK, response.Code)
				assert.Contains(t, response.Body.String(), `"delivered":false`)
				assert.Contains(t, response.Body.String(),
					`"failureReason":"`+testCase.expectedReason+`"`)
			})
		}
	})

	// 409 rather than 400: nothing typed is wrong, a setup step is missing.
	t.Run("without a setting the send is a conflict", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(TelegramDelivery{}, ErrTelegramDeliveryNotConfigured).Once()

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, true)

		require.Equal(t, http.StatusConflict, response.Code)
		assert.Contains(t, response.Body.String(), "尚未完成 Telegram 設定")
	})

	t.Run("a message that breaks a rule is a bad request", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"   "}`, true)

		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "訊息不得為空白")
	})

	t.Run("a token the system cannot open is the system being unavailable", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		fixture.telegramDeliveryRepository.EXPECT().
			FindOneByUser(mock.Anything, testsupport.SignedInViewerID).
			Return(aStoredDeliveryFor(testsupport.SignedInViewerID), nil).Once()
		fixture.secretSealProxy.EXPECT().
			Unseal(mock.Anything).
			Return("", domainerror.ErrSecretSealUnavailable).Once()

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, true)

		assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	})

	t.Run("a body that is not readable is a bad request", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{`, true)

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("the sending side failing is reported as the system's problem", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)
		expectStoredSettingOpened(fixture)
		fixture.messageDeliveryProxy.EXPECT().
			Deliver(mock.Anything, mock.Anything, mock.Anything).
			Return(DeliveryResultVo{FailureReason: DeliveryFailureUnreachable}, errors.New("build message request failed")).Once()

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, true)

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})

	t.Run("without a proof of identity the handler never runs", func(t *testing.T) {
		fixture := newTelegramDeliveryRouterUnderTest(t)

		response := fixture.send(http.MethodPost,
			"/users/me/telegram-delivery/test-message", `{"message":"哈囉"}`, false)

		assert.Equal(t, http.StatusUnauthorized, response.Code)
	})
}
