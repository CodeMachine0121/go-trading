package assistant

import (
	"context"
	"log"
	"runtime/debug"
)

// assistantAnswerWriter drives one answer to completion off the request, so a closed tab or refresh does not lose work in progress.
type assistantAnswerWriter struct {
	conversationRepository IConversationRepository
	assistantProxy         IAssistantProxy
	capabilities           assistantCapabilities
	origin                 AssistantQueryOriginVo
	exchange               AssistantExchangeDomain
}

// write loops round trips until an answer, and records how the exchange ended. It deliberately ignores the caller's
// context so a dropped connection cannot cancel the answer; per-round-trip timeouts bound it and the startup sweep cleans up after shutdowns.
func (writer assistantAnswerWriter) write() {
	executionContext := context.Background()

	// Off the request there is no HTTP recovery, so a panic here would crash the process; recover and close the exchange as failed.
	defer func() {
		panicValue := recover()
		if panicValue == nil {
			return
		}

		log.Printf("assistant answer %d panicked: %v\n%s", writer.origin.TurnID, panicValue, debug.Stack())

		writer.recordEnding(executionContext,
			writer.exchange.ToFailedTurn(writer.origin.TurnID, AssistantBrokeDown().Error()))
	}()

	exchange := writer.exchange
	for {
		reply, replyError := writer.assistantProxy.Reply(executionContext, exchange.Request())
		if replyError != nil {
			writer.recordEnding(executionContext,
				exchange.ToFailedTurn(writer.origin.TurnID, AssistantUnavailable(replyError).Error()))

			return
		}

		exchange = exchange.RecordUsage(reply.Usage)

		// Lookups come before text: the assistant often narrates alongside one, and "let me look" must not end the answer.
		if allowedCalls := exchange.AllowedCalls(reply.QueryCalls); len(allowedCalls) > 0 {
			exchange = exchange.RecordRound(
				reply.Answer, writer.capabilities.answer(executionContext, writer.origin, allowedCalls))

			continue
		}

		writer.recordEnding(executionContext, exchange.ToEndedTurn(writer.origin.TurnID, reply.Answer))

		return
	}
}

// recordEnding swallows write failures; the startup sweep reports an exchange left running as interrupted.
func (writer assistantAnswerWriter) recordEnding(executionContext context.Context, turn AssistantTurn) {
	_ = writer.conversationRepository.CompleteTurn(executionContext, turn)
}
