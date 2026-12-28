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
	liveStreamOccupancy         *LiveStreamOccupancy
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
		liveStreamOccupancy:         NewLiveStreamOccupancy(liveStreamCapacity),
	}
}

func (u *RequestAdmissionUseCase) AdmitRequest(requesterDto RequesterDto) error {
	return u.requestAllowances.Admit(
		u.requesterOf(requesterDto).Key(), u.now())
}

// AdmitCredentialRequest ignores the access token, otherwise registering accounts would buy fresh allowances.
func (u *RequestAdmissionUseCase) AdmitCredentialRequest(requesterDto RequesterDto) error {
	return u.credentialRequestAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), u.now())
}

// AdmitConnectorTokenRequest keys OAuth token exchanges and renewals strictly by client address on a ledger separate from password endpoints.
func (u *RequestAdmissionUseCase) AdmitConnectorTokenRequest(
	requesterDto RequesterDto,
) error {
	return u.connectorTokenAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), u.now())
}

// AdmitIntrospectionRequest keys verified tokens by their user ID on an isolated ledger, while invalid or missing tokens fall back to the caller address without touching valid users or general routes.
func (u *RequestAdmissionUseCase) AdmitIntrospectionRequest(
	requesterDto RequesterDto,
) error {
	return u.introspectionAllowances.Admit(
		u.requesterOf(requesterDto).Key(), u.now())
}

func (u *RequestAdmissionUseCase) OpenLiveStream(
	requesterDto RequesterDto,
) (LiveStreamSlotDto, error) {
	requesterKey := u.requesterOf(requesterDto).Key()
	if occupyError := u.liveStreamOccupancy.Occupy(requesterKey); occupyError != nil {
		return LiveStreamSlotDto{}, occupyError
	}

	return LiveStreamSlotDto{RequesterKey: requesterKey}, nil
}

func (u *RequestAdmissionUseCase) CloseLiveStream(liveStreamSlotDto LiveStreamSlotDto) {
	u.liveStreamOccupancy.Vacate(liveStreamSlotDto.RequesterKey)
}

// requesterOf checks only the token's signature and expiry, since every request pays for it; a token that
// fails falls back to the address, so nobody can spend another user's allowance.
func (u *RequestAdmissionUseCase) requesterOf(requesterDto RequesterDto) RequesterDomain {
	if requesterDto.AccessToken == "" {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	userID, identifyError := u.accessTokenReader.UserIdentifiedBy(requesterDto.AccessToken)
	if identifyError != nil {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	return NewRequesterDomain(userID, requesterDto.ClientAddress)
}
