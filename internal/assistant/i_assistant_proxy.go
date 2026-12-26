package assistant

import (
	"context"
)

//go:generate go tool mockgen -source=i_assistant_proxy.go -destination=i_assistant_proxy_mock.go -package=assistant -self_package=github.com/CodeMachine0121/go-trading/internal/assistant -mock_names=IAssistantProxy=MockAssistantProxy

// IAssistantProxy makes one stateless round trip to the assistant; the tool loop and budgets stay in the domain so they are testable without a real assistant.
type IAssistantProxy interface {
	// Reply answers or asks for capabilities to run first; unreachable, timed-out or empty replies are errors.
	Reply(executionContext context.Context, request AssistantTurnRequestVo) (AssistantReplyVo, error)
}
