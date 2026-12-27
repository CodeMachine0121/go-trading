package requestadmission

import "time"

// RequestAdmissionUseCase decides whether a requester may be served right now; the state lives in memory
// because the service always runs as a single replica.
type RequestAdmissionUseCase struct {
	accessTokenReader           IAccessTokenReader
	now                         func() time.Time
	requestAllowances           *RequestAllowanceLedger
	credentialRequestAllowances *RequestAllowanceLedger
	connectorTokenAllowances    *RequestAllowanceLedger
	introspectionAllowances     *RequestAllowanceLedger
	liveStreamOccupancy         *LiveStreamOccupancyDomain
}

func NewRequestAdmissionUseCase(
	accessTokenReader IAccessTokenReader,
	now func() time.Time,
	requestBudget RequestBudgetVo,
	credentialRequestBudget RequestBudgetVo,
	connectorTokenRequestBudget RequestBudgetVo,
	introspectionRequestBudget RequestBudgetVo,
	liveStreamCapacity LiveStreamCapacityVo,
) *RequestAdmissionUseCase {
	return &RequestAdmissionUseCase{
		accessTokenReader:           accessTokenReader,
		now:                         now,
		requestAllowances:           NewRequestAllowanceLedger(requestBudget),
		credentialRequestAllowances: NewRequestAllowanceLedger(credentialRequestBudget),
		connectorTokenAllowances:    NewRequestAllowanceLedger(connectorTokenRequestBudget),
		introspectionAllowances:     NewRequestAllowanceLedger(introspectionRequestBudget),
		liveStreamOccupancy:         NewLiveStreamOccupancyDomain(liveStreamCapacity),
	}
}

func (requestAdmissionUseCase *RequestAdmissionUseCase) AdmitRequest(requesterDto RequesterDto) error {
	return requestAdmissionUseCase.requestAllowances.Admit(
		requestAdmissionUseCase.requesterOf(requesterDto).Key(), requestAdmissionUseCase.now())
}

// AdmitCredentialRequest ignores the access token, otherwise registering accounts would buy fresh allowances.
func (requestAdmissionUseCase *RequestAdmissionUseCase) AdmitCredentialRequest(requesterDto RequesterDto) error {
	return requestAdmissionUseCase.credentialRequestAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionUseCase.now())
}

// AdmitConnectorTokenRequest keys OAuth token exchanges and renewals strictly by client address on a ledger separate from password endpoints.
func (requestAdmissionUseCase *RequestAdmissionUseCase) AdmitConnectorTokenRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionUseCase.connectorTokenAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionUseCase.now())
}

// AdmitIntrospectionRequest keys verified tokens by their user ID on an isolated ledger, while invalid or missing tokens fall back to the caller address without touching valid users or general routes.
func (requestAdmissionUseCase *RequestAdmissionUseCase) AdmitIntrospectionRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionUseCase.introspectionAllowances.Admit(
		requestAdmissionUseCase.requesterOf(requesterDto).Key(), requestAdmissionUseCase.now())
}

func (requestAdmissionUseCase *RequestAdmissionUseCase) OpenLiveStream(
	requesterDto RequesterDto,
) (LiveStreamSlotDto, error) {
	requesterKey := requestAdmissionUseCase.requesterOf(requesterDto).Key()
	if occupyError := requestAdmissionUseCase.liveStreamOccupancy.Occupy(requesterKey); occupyError != nil {
		return LiveStreamSlotDto{}, occupyError
	}

	return LiveStreamSlotDto{RequesterKey: requesterKey}, nil
}

func (requestAdmissionUseCase *RequestAdmissionUseCase) CloseLiveStream(liveStreamSlotDto LiveStreamSlotDto) {
	requestAdmissionUseCase.liveStreamOccupancy.Vacate(liveStreamSlotDto.RequesterKey)
}

// requesterOf checks only the token's signature and expiry, since every request pays for it; a token that
// fails falls back to the address, so nobody can spend another user's allowance.
func (requestAdmissionUseCase *RequestAdmissionUseCase) requesterOf(requesterDto RequesterDto) RequesterDomain {
	if requesterDto.AccessToken == "" {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	userID, identifyError := requestAdmissionUseCase.accessTokenReader.UserIdentifiedBy(requesterDto.AccessToken)
	if identifyError != nil {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	return NewRequesterDomain(userID, requesterDto.ClientAddress)
}
