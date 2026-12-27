package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// TelegramMessageDeliveryProxy never logs or returns the request address, because Telegram puts the bot token in the path.
type TelegramMessageDeliveryProxy struct {
	apiBaseUrl string
	httpClient *http.Client
}

func NewTelegramMessageDeliveryProxy(
	apiBaseUrl string, httpClient *http.Client,
) *TelegramMessageDeliveryProxy {
	return &TelegramMessageDeliveryProxy{
		apiBaseUrl: strings.TrimRight(apiBaseUrl, "/"),
		httpClient: httpClient,
	}
}

// Deliver maps every Telegram outcome, including unrecognised ones, to one of four failure reasons.
func (telegramMessageDeliveryProxy *TelegramMessageDeliveryProxy) Deliver(
	executionContext context.Context,
	credential telegramdelivery.MessageDeliveryCredentialVo,
	message string,
) (telegramdelivery.DeliveryResultVo, error) {
	body, encodeError := json.Marshal(telegramSendMessageRequest{
		ChatID: credential.ChatID,
		Text:   message,
	})
	if encodeError != nil {
		return telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable}, fmt.Errorf("build message: %w", encodeError)
	}

	request, buildError := http.NewRequestWithContext(executionContext, http.MethodPost,
		telegramMessageDeliveryProxy.apiBaseUrl+"/bot"+credential.BotToken+"/sendMessage",
		bytes.NewReader(body))
	if buildError != nil {
		// The address carries the token in its path, so it must never appear in a log or an error.
		return telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable}, errors.New("build message request failed")
	}
	request.Header.Set("Content-Type", "application/json")

	response, requestError := telegramMessageDeliveryProxy.httpClient.Do(request)
	if requestError != nil {
		// A timeout is reported distinctly from an unreachable service.
		if errors.Is(requestError, context.DeadlineExceeded) {
			return telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureTimedOut}, nil
		}

		return telegramdelivery.DeliveryResultVo{FailureReason: telegramdelivery.DeliveryFailureUnreachable}, nil
	}
	defer func() { _ = response.Body.Close() }()

	sendMessageResponse := telegramSendMessageResponse{}
	decodeError := json.NewDecoder(response.Body).Decode(&sendMessageResponse)

	// Being told to slow down is a temporary refusal, so it reads as unreachable and carries the wait Telegram asked for.
	if response.StatusCode == http.StatusTooManyRequests {
		return telegramdelivery.DeliveryResultVo{
			FailureReason: telegramdelivery.DeliveryFailureUnreachable,
			RetryAfter:    time.Duration(sendMessageResponse.Parameters.RetryAfter) * time.Second,
		}, nil
	}

	return telegramdelivery.DeliveryResultVo{
		FailureReason: sendMessageResponse.toDeliveryFailureReasonVo(response.StatusCode, decodeError),
	}, nil
}
