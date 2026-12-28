package assistant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// recordedRounds starts from an already-spent count so boundary tests don't depend on how the count advances.
func recordedRounds(limit int, spent int) AssistantQueryRoundsDomain {
	rounds := NewAssistantQueryRoundsDomain(limit)
	if spent > 0 {
		rounds = rounds.Record(spent)
	}

	return rounds
}

func TestAssistantQueryRoundsDomain_AllowsUpToTheLimitAndNoFurther(t *testing.T) {
	testCases := []struct {
		name                 string
		limit                int
		spent                int
		expectedAllows       bool
		expectedReachedLimit bool
	}{
		{name: "nothing spent yet", limit: 8, spent: 0, expectedAllows: true, expectedReachedLimit: false},
		{name: "part way through", limit: 8, spent: 3, expectedAllows: true, expectedReachedLimit: false},
		{
			name: "the last one is still allowed", limit: 8, spent: 7,
			expectedAllows: true, expectedReachedLimit: false,
		},
		{
			name: "spending the limit ends it", limit: 8, spent: 8,
			expectedAllows: false, expectedReachedLimit: true,
		},
		{
			name: "a limit of one allows exactly one", limit: 1, spent: 1,
			expectedAllows: false, expectedReachedLimit: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rounds := recordedRounds(testCase.limit, testCase.spent)

			assert.Equal(t, testCase.expectedAllows, rounds.Allows())
			assert.Equal(t, testCase.expectedReachedLimit, rounds.ReachedLimit())
			assert.Equal(t, testCase.spent, rounds.Used())
			assert.Equal(t, testCase.limit-testCase.spent, rounds.Remaining())
		})
	}
}

func TestAssistantQueryRoundsDomain_LeavesTheCountItWasAskedFromAlone(t *testing.T) {
	// Recording must not mutate the value the caller holds, since it is checked several times per answer.
	rounds := NewAssistantQueryRoundsDomain(1)

	recorded := rounds.Record(1)

	assert.Equal(t, 0, rounds.Used())
	assert.True(t, rounds.Allows())
	assert.Equal(t, 1, recorded.Used())
	assert.False(t, recorded.Allows())
}

func TestAssistantQueryRoundsDomain_RemainingNeverGoesBelowNone(t *testing.T) {
	// Asking for five with two left lets the first two through; a negative count would make the slice panic.
	rounds := NewAssistantQueryRoundsDomain(2).Record(5)

	assert.Equal(t, 0, rounds.Remaining())
	assert.False(t, rounds.Allows())
}

func TestAssistantQueryRoundsDomain_RecordsAWholeRoundAtOnce(t *testing.T) {
	// Queries are counted one by one, not by the round.
	rounds := NewAssistantQueryRoundsDomain(8).Record(3)

	assert.Equal(t, 3, rounds.Used())
	assert.Equal(t, 5, rounds.Remaining())
}
