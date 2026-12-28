package telegramdelivery

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDeliveryFailureReasonVo_ToDto(t *testing.T) {
	testCases := []struct {
		name              string
		reason            DeliveryFailureReasonVo
		expectedDelivered bool
		expectedReason    string
	}{
		{
			name:              "no reason at all means it arrived",
			reason:            DeliveryFailureNone,
			expectedDelivered: true,
			expectedReason:    "",
		},
		{
			name:              "a rejected token did not arrive",
			reason:            DeliveryFailureCredentialRejected,
			expectedDelivered: false,
			expectedReason:    "credentialRejected",
		},
		{
			name:              "an unknown chat did not arrive",
			reason:            DeliveryFailureDestinationNotFound,
			expectedDelivered: false,
			expectedReason:    "destinationNotFound",
		},
		{
			name:              "an unreachable service did not arrive",
			reason:            DeliveryFailureUnreachable,
			expectedDelivered: false,
			expectedReason:    "unreachable",
		},
		{
			name:              "running out of time did not arrive",
			reason:            DeliveryFailureTimedOut,
			expectedDelivered: false,
			expectedReason:    "timedOut",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := testCase.reason.ToDto()

			assert.Equal(t, testCase.expectedDelivered, result.Delivered)
			assert.Equal(t, testCase.expectedReason, result.FailureReason)
		})
	}
}

func TestDeliveryFailureReasonVo_KeepsTheFourApart(t *testing.T) {
	reasons := []DeliveryFailureReasonVo{
		DeliveryFailureCredentialRejected,
		DeliveryFailureDestinationNotFound,
		DeliveryFailureUnreachable,
		DeliveryFailureTimedOut,
	}

	seen := map[string]bool{}
	for _, reason := range reasons {
		spelling := reason.ToDto().FailureReason
		assert.NotEmpty(t, spelling, "每一種原因都得說得出自己是哪一種")
		assert.False(t, seen[spelling], "四種原因不得共用同一個取值：%s", spelling)
		seen[spelling] = true
	}
}
