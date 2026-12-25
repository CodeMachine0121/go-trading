package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
)

var admissionMoment = time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC)

// Each person's token names them; the expired one fails verification like a forged one would.
var (
	xiaomingRequester = dto.RequesterDto{AccessToken: "xiaoming-token", ClientAddress: "10.42.0.20"}
	xiaohuaRequester  = dto.RequesterDto{AccessToken: "xiaohua-token", ClientAddress: "10.42.0.20"}
	expiredRequester  = dto.RequesterDto{AccessToken: "expired-token", ClientAddress: "203.0.113.5"}
	anonymousAtA      = dto.RequesterDto{ClientAddress: "203.0.113.5"}
	xiaomingAtA       = dto.RequesterDto{AccessToken: "xiaoming-token", ClientAddress: "203.0.113.5"}
)

// errTokenDoesNotHold is any refusal of the reader; admission only looks at whether there is one.
var errTokenDoesNotHold = errors.New("the token does not hold")

func newRequestAdmissionApplication(t *testing.T) *application.RequestAdmissionApplication {
	mockController := gomock.NewController(t)
	accessTokenReader := mocks.NewMockIAccessTokenReader(mockController)
	accessTokenReader.EXPECT().UserIdentifiedBy("xiaoming-token").Return(uint(1), nil).AnyTimes()
	accessTokenReader.EXPECT().UserIdentifiedBy("xiaohua-token").Return(uint(2), nil).AnyTimes()
	accessTokenReader.EXPECT().UserIdentifiedBy("expired-token").
		Return(uint(0), errTokenDoesNotHold).AnyTimes()
	now := func() time.Time { return admissionMoment }

	return application.NewRequestAdmissionApplication(service.NewRequestAdmissionService(
		accessTokenReader,
		now,
		vo.RequestBudgetVo{RequestsPerMinute: 600, Burst: 120},
		vo.RequestBudgetVo{RequestsPerMinute: 10, Burst: 10},
		vo.RequestBudgetVo{RequestsPerMinute: 60, Burst: 20},
		vo.RequestBudgetVo{RequestsPerMinute: 600, Burst: 120},
		vo.LiveStreamCapacityVo{PerRequester: 20, Total: 1000},
	))
}

func TestRequestAdmissionCountsEachRequestAgainstTheRightRequester(t *testing.T) {
	testCases := []struct {
		name                string
		spendGeneral        []dto.RequesterDto
		spendCredential     []dto.RequesterDto
		spendConnectorToken []dto.RequesterDto
		spendIntrospection  []dto.RequesterDto
		admit               func(*application.RequestAdmissionApplication) error
		expectedRetryAfter  time.Duration
	}{
		{
			name:         "two users behind one address each have their own allowance",
			spendGeneral: repeatedRequester(xiaomingRequester, 120),
			admit:        admitRequest(xiaohuaRequester),
		},
		{
			name:               "an expired token counts against the address",
			spendGeneral:       repeatedRequester(anonymousAtA, 120),
			admit:              admitRequest(expiredRequester),
			expectedRetryAfter: 100 * time.Millisecond,
		},
		{
			name:               "a valid token buys no fresh credential allowance",
			spendCredential:    repeatedRequester(anonymousAtA, 10),
			admit:              admitCredentialRequest(xiaomingAtA),
			expectedRetryAfter: 6 * time.Second,
		},
		{
			name:            "the credential allowance running out leaves the general one alone",
			spendCredential: repeatedRequester(anonymousAtA, 10),
			admit:           admitRequest(anonymousAtA),
		},
		{
			name:                "a valid token buys no fresh connector token allowance",
			spendConnectorToken: repeatedRequester(anonymousAtA, 20),
			admit:               admitConnectorTokenRequest(xiaomingAtA),
			expectedRetryAfter:  time.Second,
		},
		{
			name:                "exhausting connector token allowance leaves credential allowance alone",
			spendConnectorToken: repeatedRequester(anonymousAtA, 20),
			admit:               admitCredentialRequest(anonymousAtA),
		},
		{
			name:               "two users introspected from one address each have their own introspection allowance",
			spendIntrospection: repeatedRequester(xiaomingRequester, 120),
			admit:              admitIntrospectionRequest(xiaohuaRequester),
		},
		{
			name:               "invalid token flood on introspection counts against address without starving valid users",
			spendIntrospection: repeatedRequester(expiredRequester, 120),
			admit:              admitIntrospectionRequest(xiaomingAtA),
		},
		{
			name:               "invalid token flood on introspection does not charge general allowance",
			spendIntrospection: repeatedRequester(expiredRequester, 120),
			admit:              admitRequest(anonymousAtA),
		},
		{
			name:               "invalid tokens share the address bucket on introspection",
			spendIntrospection: repeatedRequester(anonymousAtA, 120),
			admit:              admitIntrospectionRequest(expiredRequester),
			expectedRetryAfter: 100 * time.Millisecond,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestAdmissionApplication := newRequestAdmissionApplication(t)
			for _, requester := range testCase.spendGeneral {
				require.NoError(t, requestAdmissionApplication.AdmitRequest(requester))
			}
			for _, requester := range testCase.spendCredential {
				require.NoError(t, requestAdmissionApplication.AdmitCredentialRequest(requester))
			}
			for _, requester := range testCase.spendConnectorToken {
				require.NoError(t, requestAdmissionApplication.AdmitConnectorTokenRequest(requester))
			}
			for _, requester := range testCase.spendIntrospection {
				require.NoError(t, requestAdmissionApplication.AdmitIntrospectionRequest(requester))
			}

			admissionError := testCase.admit(requestAdmissionApplication)

			if testCase.expectedRetryAfter == 0 {
				assert.NoError(t, admissionError)
				return
			}
			var rateExceeded domains.RequestRateExceededError
			require.True(t, errors.As(admissionError, &rateExceeded))
			assert.Equal(t, testCase.expectedRetryAfter, rateExceeded.RetryAfter)
		})
	}
}

func TestRequestAdmissionHoldsALiveStreamPlaceUntilItCloses(t *testing.T) {
	testCases := []struct {
		name          string
		closeOne      bool
		expectedError error
	}{
		{name: "the twenty-first stream is refused", expectedError: domains.ErrLiveStreamCapacityReached},
		{name: "closing one makes room for another", closeOne: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			requestAdmissionApplication := newRequestAdmissionApplication(t)
			openedSlots := make([]dto.LiveStreamSlotDto, 0, 20)
			for range 20 {
				liveStreamSlot, openError := requestAdmissionApplication.OpenLiveStream(xiaomingRequester)
				require.NoError(t, openError)
				openedSlots = append(openedSlots, liveStreamSlot)
			}
			if testCase.closeOne {
				requestAdmissionApplication.CloseLiveStream(openedSlots[0])
			}

			_, openError := requestAdmissionApplication.OpenLiveStream(xiaomingAtA)

			assert.Equal(t, testCase.expectedError, openError)
		})
	}
}

func admitRequest(requester dto.RequesterDto) func(*application.RequestAdmissionApplication) error {
	return func(requestAdmissionApplication *application.RequestAdmissionApplication) error {
		return requestAdmissionApplication.AdmitRequest(requester)
	}
}

func admitCredentialRequest(requester dto.RequesterDto) func(*application.RequestAdmissionApplication) error {
	return func(requestAdmissionApplication *application.RequestAdmissionApplication) error {
		return requestAdmissionApplication.AdmitCredentialRequest(requester)
	}
}

func admitConnectorTokenRequest(requester dto.RequesterDto) func(*application.RequestAdmissionApplication) error {
	return func(requestAdmissionApplication *application.RequestAdmissionApplication) error {
		return requestAdmissionApplication.AdmitConnectorTokenRequest(requester)
	}
}

func admitIntrospectionRequest(requester dto.RequesterDto) func(*application.RequestAdmissionApplication) error {
	return func(requestAdmissionApplication *application.RequestAdmissionApplication) error {
		return requestAdmissionApplication.AdmitIntrospectionRequest(requester)
	}
}

func repeatedRequester(requester dto.RequesterDto, count int) []dto.RequesterDto {
	requesters := make([]dto.RequesterDto, 0, count)
	for range count {
		requesters = append(requesters, requester)
	}

	return requesters
}
