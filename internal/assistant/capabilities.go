package assistant

import (
	"context"
	"slices"
)

// assistantCapabilities are the lookups the assistant may ask for. What it is told of and what it can reach are the same
// list.
type assistantCapabilities struct {
	assistantQueries []IAssistantQuery
	declarations     []AssistantQueryDeclarationVo
}

func newAssistantCapabilities(assistantQueries []IAssistantQuery) assistantCapabilities {
	declarations := make([]AssistantQueryDeclarationVo, 0, len(assistantQueries))
	for _, assistantQuery := range assistantQueries {
		declarations = append(declarations, AssistantQueryDeclarationVo{
			Name:           assistantQuery.Name(),
			Description:    assistantQuery.Description(),
			ArgumentSchema: assistantQuery.ArgumentSchema(),
		})
	}

	return assistantCapabilities{assistantQueries: assistantQueries, declarations: declarations}
}

// answer runs lookups in the order asked; every request gets a result, as the assistant's interface requires. A refusal
// is an outcome for the assistant to read rather than a failure, so one bad lookup does not discard the ones that succeeded.
func (capabilities assistantCapabilities) answer(
	executionContext context.Context, origin AssistantQueryOriginVo, calls []AssistantQueryCallVo,
) []AssistantQueryExchangeVo {
	exchanges := make([]AssistantQueryExchangeVo, 0, len(calls))
	for _, call := range calls {
		index := slices.IndexFunc(capabilities.assistantQueries, func(assistantQuery IAssistantQuery) bool {
			return assistantQuery.Name() == call.Name
		})
		if index < 0 {
			exchanges = append(exchanges, AssistantQueryExchangeVo{
				Call:     call,
				Outcome:  "系統沒有「" + call.Name + "」這個能力。請改用已提供的能力，或告知使用者這件事辦不到。",
				Rejected: true,
			})

			continue
		}

		outcome, runError := capabilities.assistantQueries[index].Run(executionContext, origin, call.Arguments)
		if runError != nil {
			outcome = AssistantReadableReason(runError)
		}

		exchanges = append(exchanges, AssistantQueryExchangeVo{Call: call, Outcome: outcome, Rejected: runError != nil})
	}

	return exchanges
}
