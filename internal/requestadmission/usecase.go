package requestadmission

import "time"

// RequestAdmissionService decides whether a requester may be served right now; the state lives in memory
// because the service always runs as a single replica.
type RequestAdmissionService struct {
	accessTokenReader           IAccessTokenReader
	now                         func() time.Time
	requestAllowances           *RequestAllowanceLedgerDomain
	credentialRequestAllowances *RequestAllowanceLedgerDomain
	connectorTokenAllowances    *RequestAllowanceLedgerDomain
	introspectionAllowances     *RequestAllowanceLedgerDomain
	liveStreamOccupancy         *LiveStreamOccupancyDomain
}

func NewRequestAdmissionService(
	accessTokenReader IAccessTokenReader,
	now func() time.Time,
	requestBudget RequestBudgetVo,
	credentialRequestBudget RequestBudgetVo,
	connectorTokenRequestBudget RequestBudgetVo,
	introspectionRequestBudget RequestBudgetVo,
	liveStreamCapacity LiveStreamCapacityVo,
) *RequestAdmissionService {
	return &RequestAdmissionService{
		accessTokenReader:           accessTokenReader,
		now:                         now,
		requestAllowances:           NewRequestAllowanceLedgerDomain(requestBudget),
		credentialRequestAllowances: NewRequestAllowanceLedgerDomain(credentialRequestBudget),
		connectorTokenAllowances:    NewRequestAllowanceLedgerDomain(connectorTokenRequestBudget),
		introspectionAllowances:     NewRequestAllowanceLedgerDomain(introspectionRequestBudget),
		liveStreamOccupancy:         NewLiveStreamOccupancyDomain(liveStreamCapacity),
	}
}

func (requestAdmissionService *RequestAdmissionService) AdmitRequest(requesterDto RequesterDto) error {
	return requestAdmissionService.requestAllowances.Admit(
		requestAdmissionService.requesterOf(requesterDto).Key(), requestAdmissionService.now())
}

// AdmitCredentialRequest ignores the access token, otherwise registering accounts would buy fresh allowances.
func (requestAdmissionService *RequestAdmissionService) AdmitCredentialRequest(requesterDto RequesterDto) error {
	return requestAdmissionService.credentialRequestAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionService.now())
}

// AdmitConnectorTokenRequest keys OAuth token exchanges and renewals strictly by client address on a ledger separate from password endpoints.
func (requestAdmissionService *RequestAdmissionService) AdmitConnectorTokenRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionService.connectorTokenAllowances.Admit(
		NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionService.now())
}

// AdmitIntrospectionRequest keys verified tokens by their user ID on an isolated ledger, while invalid or missing tokens fall back to the caller address without touching valid users or general routes.
func (requestAdmissionService *RequestAdmissionService) AdmitIntrospectionRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionService.introspectionAllowances.Admit(
		requestAdmissionService.requesterOf(requesterDto).Key(), requestAdmissionService.now())
}

func (requestAdmissionService *RequestAdmissionService) OpenLiveStream(
	requesterDto RequesterDto,
) (LiveStreamSlotDto, error) {
	requesterKey := requestAdmissionService.requesterOf(requesterDto).Key()
	if occupyError := requestAdmissionService.liveStreamOccupancy.Occupy(requesterKey); occupyError != nil {
		return LiveStreamSlotDto{}, occupyError
	}

	return LiveStreamSlotDto{RequesterKey: requesterKey}, nil
}

func (requestAdmissionService *RequestAdmissionService) CloseLiveStream(liveStreamSlotDto LiveStreamSlotDto) {
	requestAdmissionService.liveStreamOccupancy.Vacate(liveStreamSlotDto.RequesterKey)
}

// requesterOf checks only the token's signature and expiry, since every request pays for it; a token that
// fails falls back to the address, so nobody can spend another user's allowance.
func (requestAdmissionService *RequestAdmissionService) requesterOf(requesterDto RequesterDto) RequesterDomain {
	if requesterDto.AccessToken == "" {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	userID, identifyError := requestAdmissionService.accessTokenReader.UserIdentifiedBy(requesterDto.AccessToken)
	if identifyError != nil {
		return NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	return NewRequesterDomain(userID, requesterDto.ClientAddress)
}

type RequestAdmissionApplication struct {
	requestAdmissionService *RequestAdmissionService
}

func NewRequestAdmissionApplication(requestAdmissionService *RequestAdmissionService) *RequestAdmissionApplication {
	return &RequestAdmissionApplication{requestAdmissionService: requestAdmissionService}
}

func (requestAdmissionApplication *RequestAdmissionApplication) AdmitRequest(requesterDto RequesterDto) error {
	return requestAdmissionApplication.requestAdmissionService.AdmitRequest(requesterDto)
}

func (requestAdmissionApplication *RequestAdmissionApplication) AdmitCredentialRequest(requesterDto RequesterDto) error {
	return requestAdmissionApplication.requestAdmissionService.AdmitCredentialRequest(requesterDto)
}

func (requestAdmissionApplication *RequestAdmissionApplication) AdmitConnectorTokenRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionApplication.requestAdmissionService.AdmitConnectorTokenRequest(requesterDto)
}

func (requestAdmissionApplication *RequestAdmissionApplication) AdmitIntrospectionRequest(
	requesterDto RequesterDto,
) error {
	return requestAdmissionApplication.requestAdmissionService.AdmitIntrospectionRequest(requesterDto)
}

func (requestAdmissionApplication *RequestAdmissionApplication) OpenLiveStream(
	requesterDto RequesterDto,
) (LiveStreamSlotDto, error) {
	return requestAdmissionApplication.requestAdmissionService.OpenLiveStream(requesterDto)
}

func (requestAdmissionApplication *RequestAdmissionApplication) CloseLiveStream(liveStreamSlotDto LiveStreamSlotDto) {
	requestAdmissionApplication.requestAdmissionService.CloseLiveStream(liveStreamSlotDto)
}
