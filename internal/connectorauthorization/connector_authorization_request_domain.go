package connectorauthorization

import (
	"net/url"
	"time"
)

type ConnectorAuthorizationRequestDomain struct {
	authorizationRequest ConnectorAuthorizationRequest
	trustedRedirectUris  []string
}

func NewConnectorAuthorizationRequestDomain(
	authorizationRequest ConnectorAuthorizationRequest, trustedRedirectUris []string,
) ConnectorAuthorizationRequestDomain {
	return ConnectorAuthorizationRequestDomain{
		authorizationRequest: authorizationRequest,
		trustedRedirectUris:  trustedRedirectUris,
	}
}

// Open treats the expiry instant itself as past, a decided request as gone, and one without a resource as gone too since its code could never be exchanged.
func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) Open(now time.Time) bool {
	return connectorAuthorizationRequestDomain.authorizationRequest.Resource != "" &&
		connectorAuthorizationRequestDomain.authorizationRequest.DecidedAt == nil &&
		now.Before(connectorAuthorizationRequestDomain.authorizationRequest.ExpiresAt)
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ID() uint {
	return connectorAuthorizationRequestDomain.authorizationRequest.ID
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ConnectorClientIdentifier() string {
	return connectorAuthorizationRequestDomain.authorizationRequest.ConnectorClientIdentifier
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ToDto(
	clientName string,
) ConnectorAuthorizationRequestDto {
	return ConnectorAuthorizationRequestDto{
		ClientName: clientName,
		ExpiresAt:  connectorAuthorizationRequestDomain.authorizationRequest.ExpiresAt.UTC(),
	}
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ToAuthorizationCode(
	userID uint, codeDigest string, now time.Time, lifetime time.Duration,
) ConnectorAuthorizationCode {
	authorizationRequest := connectorAuthorizationRequestDomain.authorizationRequest

	return ConnectorAuthorizationCode{
		CodeDigest:                codeDigest,
		UserID:                    userID,
		ConnectorClientIdentifier: authorizationRequest.ConnectorClientIdentifier,
		RedirectUri:               authorizationRequest.RedirectUri,
		CodeChallenge:             authorizationRequest.CodeChallenge,
		Resource:                  authorizationRequest.Resource,
		ExpiresAt:                 now.Add(lifetime).UTC(),
		CreatedAt:                 now.UTC(),
	}
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) ApprovalRedirect(
	code string,
) (ConnectorAuthorizationRedirectDto, error) {
	return connectorAuthorizationRequestDomain.redirectWith(url.Values{"code": {code}})
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) DenialRedirect() (
	ConnectorAuthorizationRedirectDto, error,
) {
	return connectorAuthorizationRequestDomain.redirectWith(url.Values{"error": {"access_denied"}})
}

func (connectorAuthorizationRequestDomain ConnectorAuthorizationRequestDomain) redirectWith(
	parameters url.Values,
) (ConnectorAuthorizationRedirectDto, error) {
	authorizationRequest := connectorAuthorizationRequestDomain.authorizationRequest

	redirectUri, redirectUriError := NewConnectorRedirectUriDomain(
		authorizationRequest.RedirectUri, connectorAuthorizationRequestDomain.trustedRedirectUris)
	if redirectUriError != nil {
		return ConnectorAuthorizationRedirectDto{}, redirectUriError
	}
	if authorizationRequest.State != "" {
		parameters.Set("state", authorizationRequest.State)
	}

	return ConnectorAuthorizationRedirectDto{RedirectTo: redirectUri.WithParameters(parameters)}, nil
}
