package requestadmission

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
