package assistant

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// decodedArguments reads what the assistant sent to a tool; a field the tool does not know is ignored.
func decodedArguments[Arguments any](argumentText string) (Arguments, error) {
	var arguments Arguments
	if decodeError := json.Unmarshal([]byte(argumentText), &arguments); decodeError != nil {
		return arguments, argumentsUnreadable(decodeError)
	}

	return arguments, nil
}

// strictlyDecodedArguments reads a rewrite its owner is shown before it is written: a field the tool does not know is
// refused rather than dropped, so what the owner reviews is exactly what gets written.
func strictlyDecodedArguments[Arguments any](argumentText string) (Arguments, error) {
	var arguments Arguments
	decoder := json.NewDecoder(strings.NewReader(argumentText))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&arguments); decodeError != nil {
		return arguments, argumentsUnreadable(decodeError)
	}
	// Anything after the arguments would be shown to the owner yet never written, and would break reading them back.
	if decoder.More() {
		return arguments, fmt.Errorf("%w: 參數只能是一個 JSON 物件，後面不得再有其他內容", ErrAssistantQueryArgument)
	}

	return arguments, nil
}

func argumentsUnreadable(decodeError error) error {
	return fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
		wiretypename.Keep(decodeError, wiretypename.AssistantQueries))
}

// renderedOutcome writes what a tool found as the text the assistant reads; subject names it in the error.
func renderedOutcome[Outcome any](subject string, outcome Outcome) (string, error) {
	payload, marshalError := json.Marshal(outcome)
	if marshalError != nil {
		return "", fmt.Errorf("render %s: %w", subject, marshalError)
	}

	return string(payload), nil
}
