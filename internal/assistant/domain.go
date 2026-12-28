package assistant

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// AssistantAskDomain is a non-empty question, validated apart from any conversation because a new question has none
// yet.
type AssistantAskDomain struct {
	question string
}

// NewAssistantAskDomain trims blanks before validating, so an all-blank question is refused.
func NewAssistantAskDomain(question string) (AssistantAskDomain, error) {
	trimmedQuestion := strings.TrimSpace(question)
	if trimmedQuestion == "" {
		return AssistantAskDomain{}, fmt.Errorf("%w: 必須寫點什麼才問得起來", ErrAssistantAskEmpty)
	}

	return AssistantAskDomain{question: trimmedQuestion}, nil
}

func (a AssistantAskDomain) Question() string {
	return a.question
}

// ErrAssistantAskEmpty marks a question that is empty or blanks only.
var ErrAssistantAskEmpty = errors.New("assistant ask is empty")

var ErrConversationNotFound = errors.New("conversation not found")

// ErrDailyUsageAllowanceExhausted is distinct from validation failures because the question was fine; the reader must
// wait, not rewrite.
var ErrDailyUsageAllowanceExhausted = errors.New("daily usage allowance exhausted")

// ErrAssistantUnavailable covers an unreachable, too slow or silent assistant, all answered by retrying later.
var ErrAssistantUnavailable = errors.New("assistant unavailable")

// ErrAssistantAnswerInProgress marks a question sent while the conversation's previous answer is still being written.
var ErrAssistantAnswerInProgress = errors.New("assistant answer in progress")

// ErrAssistantQueryArgument is returned to the assistant as a refusal reason, not to the caller as a failure.
var ErrAssistantQueryArgument = errors.New("assistant query argument rejected")

// foreignStrategyScriptFailedSentence is the only thing the assistant learns when someone else's script fails.
const foreignStrategyScriptFailedSentence = "這支策略腳本不是你的，它執行失敗，不提供細節"

// AssistantReadableReason is the single exit through which every refusal reaches the assistant, so wording
// someone else controls is replaced here once rather than in each capability.
func AssistantReadableReason(refusal error) string {
	if errors.Is(refusal, strategyscript.ErrForeignStrategyScriptFailed) {
		return foreignStrategyScriptFailedSentence
	}

	return refusal.Error()
}

// ConversationNotFound is shared by the store and the service so both give the same message.
func ConversationNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的對話", ErrConversationNotFound, id)
}

// DailyUsageAllowanceExhausted names when the allowance resets.
func DailyUsageAllowanceExhausted(allowance int, resetsAt time.Time) error {
	return fmt.Errorf(
		"%w: 今日助手用量額度 %d 已用盡，於 %s 重置",
		ErrDailyUsageAllowanceExhausted, allowance, resetsAt.Format(time.RFC3339))
}

// AssistantUnavailable wraps the cause so timeouts and outages stay distinguishable in logs.
func AssistantUnavailable(cause error) error {
	return fmt.Errorf("%w: 助手目前沒有回應，請稍後再試: %w", ErrAssistantUnavailable, cause)
}

// AssistantAnsweredNothing treats a blank answer as an unavailable assistant.
func AssistantAnsweredNothing() error {
	return fmt.Errorf("%w: 助手回了空白的答案，請稍後再試", ErrAssistantUnavailable)
}

// AssistantTurnNotFound means the conversation was deleted while the answer was being written, so it reuses
// ErrConversationNotFound.
func AssistantTurnNotFound(turnID uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的問答", ErrConversationNotFound, turnID)
}

// AssistantBrokeDown closes an answer after an unexpected failure; details go to the log.
func AssistantBrokeDown() error {
	return fmt.Errorf("%w: 這則回答在產生的過程中出錯了，請再問一次", ErrAssistantUnavailable)
}

// AssistantAnswerInProgress words ErrAssistantAnswerInProgress: one conversation answers one question at a time.
func AssistantAnswerInProgress() error {
	return fmt.Errorf(
		"%w: 這段對話上還有一則回答正在進行中，請等它結束再問下一句",
		ErrAssistantAnswerInProgress)
}

// AssistantAnswerInterruptedByRestart is written at startup, since shutdown cannot be relied on to clean up running
// answers.
func AssistantAnswerInterruptedByRestart() string {
	return "系統重新啟動時中斷了這則回答，請再問一次"
}
