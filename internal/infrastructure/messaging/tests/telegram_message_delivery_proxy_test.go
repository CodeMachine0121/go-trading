package messaging_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/messaging"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

var aCredential = telegramdelivery.MessageDeliveryCredentialVo{
	BotToken: "123456:AAHqwertyuiop1234",
	ChatID:   "987654",
}

func telegramAnswering(
	t *testing.T, statusCode int, body string,
) *messaging.TelegramMessageDeliveryProxy {
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(statusCode)
			_, _ = writer.Write([]byte(body))
		}))
	t.Cleanup(server.Close)

	return messaging.NewTelegramMessageDeliveryProxy(server.URL, server.Client())
}

func TestTelegramMessageDeliveryProxyReportsAMessageThatWentThrough(t *testing.T) {
	proxy := telegramAnswering(t, http.StatusOK, `{"ok":true}`)

	result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

	require.NoError(t, err)
	assert.Equal(t, telegramdelivery.DeliveryFailureNone, result.FailureReason)
}

func TestTelegramMessageDeliveryProxySendsAsTheBotIntoTheChat(t *testing.T) {
	sentPath := ""
	sentBody := ""
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			sentPath = request.URL.Path
			readBody, _ := io.ReadAll(request.Body)
			sentBody = string(readBody)
			_, _ = writer.Write([]byte(`{"ok":true}`))
		}))
	t.Cleanup(server.Close)

	proxy := messaging.NewTelegramMessageDeliveryProxy(server.URL+"/", server.Client())

	_, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

	require.NoError(t, err)
	assert.Equal(t, "/bot123456:AAHqwertyuiop1234/sendMessage", sentPath,
		"多給一條斜線的位址不該變成兩條")

	sentMessage := map[string]string{}
	require.NoError(t, json.Unmarshal([]byte(sentBody), &sentMessage))
	assert.Equal(t, "987654", sentMessage["chat_id"])
	assert.Equal(t, "哈囉", sentMessage["text"],
		"測試訊息照使用者打的字面送出，不做任何格式解讀")
}

func TestTelegramMessageDeliveryProxySortsEveryRefusalIntoOneOfTheFourReasons(t *testing.T) {
	testCases := []struct {
		name           string
		statusCode     int
		body           string
		expectedReason telegramdelivery.DeliveryFailureReasonVo
	}{
		{
			name:           "a token the destination will not accept",
			statusCode:     http.StatusUnauthorized,
			body:           `{"ok":false,"error_code":401,"description":"Unauthorized"}`,
			expectedReason: telegramdelivery.DeliveryFailureCredentialRejected,
		},
		{
			name:           "a path that does not exist because the token does not",
			statusCode:     http.StatusNotFound,
			body:           `{"ok":false,"error_code":404,"description":"Not Found"}`,
			expectedReason: telegramdelivery.DeliveryFailureCredentialRejected,
		},
		{
			name:           "a chat the destination does not know",
			statusCode:     http.StatusBadRequest,
			body:           `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
			expectedReason: telegramdelivery.DeliveryFailureDestinationNotFound,
		},
		{
			name:           "a chat that blocked the bot",
			statusCode:     http.StatusForbidden,
			body:           `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`,
			expectedReason: telegramdelivery.DeliveryFailureDestinationNotFound,
		},
		{
			// Correct token and chat, but nobody has started the bot yet; this must blame the chat so the person knows the fix.
			name:           "a person who has never started the bot",
			statusCode:     http.StatusForbidden,
			body:           `{"ok":false,"error_code":403,"description":"Forbidden: bot can't initiate conversation with a user"}`,
			expectedReason: telegramdelivery.DeliveryFailureDestinationNotFound,
		},
		{
			name:           "a chat with no identifier at all",
			statusCode:     http.StatusBadRequest,
			body:           `{"ok":false,"error_code":400,"description":"Bad Request: chat_id is empty"}`,
			expectedReason: telegramdelivery.DeliveryFailureDestinationNotFound,
		},
		{
			name:           "a refusal worded in a way nothing here recognises",
			statusCode:     http.StatusBadRequest,
			body:           `{"ok":false,"error_code":400,"description":"Bad Request: something new"}`,
			expectedReason: telegramdelivery.DeliveryFailureUnreachable,
		},
		{
			name:           "the destination having trouble of its own",
			statusCode:     http.StatusInternalServerError,
			body:           `{"ok":false,"error_code":500,"description":"Internal Server Error"}`,
			expectedReason: telegramdelivery.DeliveryFailureUnreachable,
		},
		{
			name:           "an answer that cannot be read at all",
			statusCode:     http.StatusOK,
			body:           `<html>maintenance</html>`,
			expectedReason: telegramdelivery.DeliveryFailureUnreachable,
		},
		{
			name:           "an answer that contradicts its own status",
			statusCode:     http.StatusOK,
			body:           `{"ok":false,"description":"who knows"}`,
			expectedReason: telegramdelivery.DeliveryFailureUnreachable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			proxy := telegramAnswering(t, testCase.statusCode, testCase.body)

			result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

			require.NoError(t, err,
				"對方拒絕是一次問到答案的詢問，不是這一側壞掉")
			assert.Equal(t, testCase.expectedReason, result.FailureReason)
		})
	}
}

func TestTelegramMessageDeliveryProxyTellsRunningOutOfTimeApartFromNotBeingThere(t *testing.T) {
	// slowTelegram sleeps rather than waiting on cancellation, since the test server will not shut down while a handler blocks.
	slowTelegram := func(t *testing.T) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(
			func(writer http.ResponseWriter, request *http.Request) {
				time.Sleep(300 * time.Millisecond)
				_, _ = writer.Write([]byte(`{"ok":true}`))
			}))
		t.Cleanup(server.Close)

		return server
	}

	t.Run("an answer that never comes in time", func(t *testing.T) {
		server := slowTelegram(t)

		proxy := messaging.NewTelegramMessageDeliveryProxy(
			server.URL, &http.Client{Timeout: 30 * time.Millisecond})

		result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

		require.NoError(t, err)
		assert.Equal(t, telegramdelivery.DeliveryFailureTimedOut, result.FailureReason)
	})

	t.Run("a caller who gave up before the answer came", func(t *testing.T) {
		server := slowTelegram(t)

		proxy := messaging.NewTelegramMessageDeliveryProxy(server.URL, server.Client())
		executionContext, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()

		result, err := proxy.Deliver(executionContext, aCredential, "哈囉")

		require.NoError(t, err)
		assert.Equal(t, telegramdelivery.DeliveryFailureTimedOut, result.FailureReason)
	})

	t.Run("nothing listening at all", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(
			func(writer http.ResponseWriter, request *http.Request) {}))
		address := server.URL
		server.Close()

		proxy := messaging.NewTelegramMessageDeliveryProxy(
			address, &http.Client{Timeout: time.Second})

		result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

		require.NoError(t, err)
		assert.Equal(t, telegramdelivery.DeliveryFailureUnreachable, result.FailureReason)
	})
}

func TestTelegramMessageDeliveryProxyNeverPutsTheAddressInWhatItReturns(t *testing.T) {
	proxy := messaging.NewTelegramMessageDeliveryProxy(
		"http://127.0.0.1:1/never-listening", &http.Client{Timeout: 200 * time.Millisecond})

	result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

	require.NoError(t, err)
	assert.Equal(t, telegramdelivery.DeliveryFailureUnreachable, result.FailureReason)
	assert.False(t, strings.Contains(string(result.FailureReason), "AAHqwertyuiop"))
}

func TestTelegramMessageDeliveryProxyReportsItsOwnFailureWithoutTheToken(t *testing.T) {
	proxy := messaging.NewTelegramMessageDeliveryProxy("://not-an-address", http.DefaultClient)

	result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

	require.Error(t, err)
	assert.Equal(t, telegramdelivery.DeliveryFailureUnreachable, result.FailureReason)
	assert.NotContains(t, err.Error(), "AAHqwertyuiop1234")
	assert.NotContains(t, err.Error(), "not-an-address")
}

func TestTelegramMessageDeliveryProxyCarriesTheWaitTelegramAsksFor(t *testing.T) {
	testCases := []struct {
		name               string
		statusCode         int
		body               string
		expectedReason     telegramdelivery.DeliveryFailureReasonVo
		expectedRetryAfter time.Duration
	}{
		{
			name:               "told to slow down for seven seconds",
			statusCode:         http.StatusTooManyRequests,
			body:               `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 7","parameters":{"retry_after":7}}`,
			expectedReason:     telegramdelivery.DeliveryFailureUnreachable,
			expectedRetryAfter: 7 * time.Second,
		},
		{
			name:               "told to slow down without saying for how long",
			statusCode:         http.StatusTooManyRequests,
			body:               `{"ok":false,"error_code":429,"description":"Too Many Requests"}`,
			expectedReason:     telegramdelivery.DeliveryFailureUnreachable,
			expectedRetryAfter: 0,
		},
		{
			name:               "a delivered message asks for no wait",
			statusCode:         http.StatusOK,
			body:               `{"ok":true,"result":{}}`,
			expectedReason:     telegramdelivery.DeliveryFailureNone,
			expectedRetryAfter: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			proxy := telegramAnswering(t, testCase.statusCode, testCase.body)

			result, err := proxy.Deliver(t.Context(), aCredential, "哈囉")

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedReason, result.FailureReason)
			assert.Equal(t, testCase.expectedRetryAfter, result.RetryAfter)
		})
	}
}
