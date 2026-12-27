package claude

import (
	"github.com/anthropics/anthropic-sdk-go"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
)

// claudeAnswer is what Claude said in one round trip.
type claudeAnswer struct {
	message *anthropic.Message
}

// toAssistantReplyVo counts cached tokens in usage too, because the daily allowance caps total consumption.
func (claudeAnswer claudeAnswer) toAssistantReplyVo() assistant.AssistantReplyVo {
	answer := ""
	queryCalls := make([]assistant.AssistantQueryCallVo, 0)

	for _, block := range claudeAnswer.message.Content {
		switch contentBlock := block.AsAny().(type) {
		case anthropic.TextBlock:
			answer += contentBlock.Text
		case anthropic.ToolUseBlock:
			queryCalls = append(queryCalls, assistant.AssistantQueryCallVo{
				CallID:    contentBlock.ID,
				Name:      contentBlock.Name,
				Arguments: string(contentBlock.Input),
			})
		}
	}

	return assistant.AssistantReplyVo{
		Answer:     answer,
		QueryCalls: queryCalls,
		Usage: int(claudeAnswer.message.Usage.InputTokens +
			claudeAnswer.message.Usage.OutputTokens +
			claudeAnswer.message.Usage.CacheCreationInputTokens +
			claudeAnswer.message.Usage.CacheReadInputTokens),
	}
}
