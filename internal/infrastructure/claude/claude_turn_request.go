package claude

import (
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
)

// queryLimitReachedNote is appended to the last message rather than the system prompt so the cached prefix stays intact.
const queryLimitReachedNote = "【系統】本次回答的工具查詢次數已用盡，不會再執行任何查詢。" +
	"請就目前已取得的資料作答，並明白說出你還缺什麼、因此結論到什麼程度為止。"

// toolSchema holds a parsed JSON schema; the loose value type is required by the SDK.
type toolSchema struct {
	Properties map[string]any `json:"properties"`
	Required   []string       `json:"required"`
}

// claudeTurnRequest is a turn on its way out: it knows how to say itself the way Claude is asked.
type claudeTurnRequest assistant.AssistantTurnRequestVo

// toTools fails the round trip on an unparseable schema instead of offering a tool the assistant cannot call correctly.
func (turnRequest claudeTurnRequest) toTools() ([]anthropic.ToolUnionParam, error) {
	tools := make([]anthropic.ToolUnionParam, 0, len(turnRequest.Declarations))
	for _, declaration := range turnRequest.Declarations {
		schema := toolSchema{}
		if unmarshalError := json.Unmarshal([]byte(declaration.ArgumentSchema), &schema); unmarshalError != nil {
			return nil, fmt.Errorf("read argument schema of %s: %w", declaration.Name, unmarshalError)
		}

		tool := anthropic.ToolParam{
			Name:        declaration.Name,
			Description: anthropic.String(declaration.Description),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: schema.Properties,
				Required:   schema.Required,
			},
		}

		tools = append(tools, anthropic.ToolUnionParam{OfTool: &tool})
	}

	return tools, nil
}

// toMessages replays each lookup round whole, text and all tool calls in one assistant turn and all results in one reply, so the assistant keeps its reasoning and keeps batching lookups.
func (turnRequest claudeTurnRequest) toMessages() []anthropic.MessageParam {
	messages := make([]anthropic.MessageParam, 0, len(turnRequest.Messages)+len(turnRequest.Rounds)*2)

	for _, message := range turnRequest.Messages {
		if message.Role == assistant.AssistantMessageRoleAnswer {
			messages = append(messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(message.Content)))
			continue
		}

		messages = append(messages, anthropic.NewUserMessage(anthropic.NewTextBlock(message.Content)))
	}

	for _, round := range turnRequest.Rounds {
		assistantBlocks := make([]anthropic.ContentBlockParamUnion, 0, len(round.Exchanges)+1)
		if round.Narration != "" {
			assistantBlocks = append(assistantBlocks, anthropic.NewTextBlock(round.Narration))
		}

		resultBlocks := make([]anthropic.ContentBlockParamUnion, 0, len(round.Exchanges))

		for _, exchange := range round.Exchanges {
			assistantBlocks = append(assistantBlocks, anthropic.NewToolUseBlock(
				exchange.Call.CallID,
				json.RawMessage(exchange.Call.Arguments),
				exchange.Call.Name,
			))
			resultBlocks = append(resultBlocks, anthropic.NewToolResultBlock(
				exchange.Call.CallID, exchange.Outcome, exchange.Rejected,
			))
		}

		messages = append(messages,
			anthropic.NewAssistantMessage(assistantBlocks...),
			anthropic.NewUserMessage(resultBlocks...))
	}

	if turnRequest.QueryLimitReached && len(messages) > 0 {
		lastMessage := &messages[len(messages)-1]
		lastMessage.Content = append(lastMessage.Content, anthropic.NewTextBlock(queryLimitReachedNote))
	}

	return messages
}
