package service

import (
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// RequestAdmissionService decides whether a requester may be served right now; the state lives in memory
// because the service always runs as a single replica.
type RequestAdmissionService struct {
	accessTokenReader           domaininterface.IAccessTokenReader
	clockProxy                  domaininterface.IClockProxy
	requestAllowances           *domains.RequestAllowanceLedgerDomain
	credentialRequestAllowances *domains.RequestAllowanceLedgerDomain
	connectorTokenAllowances    *domains.RequestAllowanceLedgerDomain
	introspectionAllowances     *domains.RequestAllowanceLedgerDomain
	liveStreamOccupancy         *domains.LiveStreamOccupancyDomain
}

func NewRequestAdmissionService(
	accessTokenReader domaininterface.IAccessTokenReader,
	clockProxy domaininterface.IClockProxy,
	requestBudget vo.RequestBudgetVo,
	credentialRequestBudget vo.RequestBudgetVo,
	connectorTokenRequestBudget vo.RequestBudgetVo,
	introspectionRequestBudget vo.RequestBudgetVo,
	liveStreamCapacity vo.LiveStreamCapacityVo,
) *RequestAdmissionService {
	return &RequestAdmissionService{
		accessTokenReader:           accessTokenReader,
		clockProxy:                  clockProxy,
		requestAllowances:           domains.NewRequestAllowanceLedgerDomain(requestBudget),
		credentialRequestAllowances: domains.NewRequestAllowanceLedgerDomain(credentialRequestBudget),
		connectorTokenAllowances:    domains.NewRequestAllowanceLedgerDomain(connectorTokenRequestBudget),
		introspectionAllowances:     domains.NewRequestAllowanceLedgerDomain(introspectionRequestBudget),
		liveStreamOccupancy:         domains.NewLiveStreamOccupancyDomain(liveStreamCapacity),
	}
}

func (requestAdmissionService *RequestAdmissionService) AdmitRequest(requesterDto dto.RequesterDto) error {
	return requestAdmissionService.requestAllowances.Admit(
		requestAdmissionService.requesterOf(requesterDto).Key(), requestAdmissionService.clockProxy.Now())
}

// AdmitCredentialRequest ignores the access token, otherwise registering accounts would buy fresh allowances.
func (requestAdmissionService *RequestAdmissionService) AdmitCredentialRequest(requesterDto dto.RequesterDto) error {
	return requestAdmissionService.credentialRequestAllowances.Admit(
		domains.NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionService.clockProxy.Now())
}

// AdmitConnectorTokenRequest keys OAuth token exchanges and renewals strictly by client address on a ledger separate from password endpoints.
func (requestAdmissionService *RequestAdmissionService) AdmitConnectorTokenRequest(
	requesterDto dto.RequesterDto,
) error {
	return requestAdmissionService.connectorTokenAllowances.Admit(
		domains.NewRequesterDomain(0, requesterDto.ClientAddress).Key(), requestAdmissionService.clockProxy.Now())
}

// AdmitIntrospectionRequest keys verified tokens by their user ID on an isolated ledger, while invalid or missing tokens fall back to the caller address without touching valid users or general routes.
func (requestAdmissionService *RequestAdmissionService) AdmitIntrospectionRequest(
	requesterDto dto.RequesterDto,
) error {
	return requestAdmissionService.introspectionAllowances.Admit(
		requestAdmissionService.requesterOf(requesterDto).Key(), requestAdmissionService.clockProxy.Now())
}

func (requestAdmissionService *RequestAdmissionService) OpenLiveStream(
	requesterDto dto.RequesterDto,
) (dto.LiveStreamSlotDto, error) {
	requesterKey := requestAdmissionService.requesterOf(requesterDto).Key()
	if occupyError := requestAdmissionService.liveStreamOccupancy.Occupy(requesterKey); occupyError != nil {
		return dto.LiveStreamSlotDto{}, occupyError
	}

	return dto.LiveStreamSlotDto{RequesterKey: requesterKey}, nil
}

func (requestAdmissionService *RequestAdmissionService) CloseLiveStream(liveStreamSlotDto dto.LiveStreamSlotDto) {
	requestAdmissionService.liveStreamOccupancy.Vacate(liveStreamSlotDto.RequesterKey)
}

// requesterOf checks only the token's signature and expiry, since every request pays for it; a token that
// fails falls back to the address, so nobody can spend another user's allowance.
func (requestAdmissionService *RequestAdmissionService) requesterOf(requesterDto dto.RequesterDto) domains.RequesterDomain {
	if requesterDto.AccessToken == "" {
		return domains.NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	userID, identifyError := requestAdmissionService.accessTokenReader.UserIdentifiedBy(requesterDto.AccessToken)
	if identifyError != nil {
		return domains.NewRequesterDomain(0, requesterDto.ClientAddress)
	}

	return domains.NewRequesterDomain(userID, requesterDto.ClientAddress)
}
