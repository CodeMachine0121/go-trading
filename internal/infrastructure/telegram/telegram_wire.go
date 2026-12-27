package telegram

import (
	"net/http"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
)

// telegramSendMessageRequest keeps the chat ID as text because Telegram accepts both numeric IDs and @names.
type telegramSendMessageRequest struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

// telegramSendMessageResponse keeps Description because it is the only way to tell a rejected token from an unknown chat.
type telegramSendMessageResponse struct {
	Ok          bool                       `json:"ok"`
	ErrorCode   int                        `json:"error_code"`
	Description string                     `json:"description"`
	Parameters  telegramResponseParameters `json:"parameters"`
}

// telegramResponseParameters carries retry_after, the seconds Telegram wants a sender to wait after being told to slow down.
type telegramResponseParameters struct {
	RetryAfter int `json:"retry_after"`
}

// unknownChatDescriptions are the phrases that blame the chat rather than the token; Telegram offers no structured way to tell them apart.
var unknownChatDescriptions = []string{
	"chat not found",
	// The bot cannot message first until someone has started it, the likeliest first-send failure.
	"can't initiate conversation",
	"bot can't send messages to bots",
	"chat_id is empty",
	"group chat was upgraded",
	"bot was blocked by the user",
	"bot was kicked",
	"user is deactivated",
	"peer_id_invalid",
}

// BlamesTheChat returns false for unfamiliar wording, so the caller reports unreachable rather than guessing.
func (sendMessageResponse telegramSendMessageResponse) BlamesTheChat() bool {
	loweredDescription := strings.ToLower(sendMessageResponse.Description)
	for _, phrase := range unknownChatDescriptions {
		if strings.Contains(loweredDescription, phrase) {
			return true
		}
	}

	return false
}

// toDeliveryFailureReasonVo treats an undecodable answer as unreachable rather than an error; what could still be read of it counts.
func (sendMessageResponse telegramSendMessageResponse) toDeliveryFailureReasonVo(
	statusCode int, decodeError error,
) telegramdelivery.DeliveryFailureReasonVo {
	if decodeError == nil && sendMessageResponse.Ok {
		return telegramdelivery.DeliveryFailureNone
	}
	if statusCode == http.StatusOK && decodeError == nil {
		// A 200 with ok:false is treated as unreachable so nobody is told to change anything.
		return telegramdelivery.DeliveryFailureUnreachable
	}

	// Telegram answers 404 for an unknown token, because the token is part of the path.
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusNotFound {
		return telegramdelivery.DeliveryFailureCredentialRejected
	}

	if statusCode == http.StatusBadRequest || statusCode == http.StatusForbidden {
		if sendMessageResponse.BlamesTheChat() {
			return telegramdelivery.DeliveryFailureDestinationNotFound
		}

		// Unfamiliar wording is not guessed at; telling someone to retry is cheaper than sending them to regenerate a working token.
		return telegramdelivery.DeliveryFailureUnreachable
	}

	return telegramdelivery.DeliveryFailureUnreachable
}
