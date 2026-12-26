package connectorauthorization

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type ConnectorClientDomain struct {
	connectorClient     ConnectorClient
	trustedRedirectUris []string
}

func NewConnectorClientDomain(
	connectorClient ConnectorClient, trustedRedirectUris []string,
) ConnectorClientDomain {
	return ConnectorClientDomain{connectorClient: connectorClient, trustedRedirectUris: trustedRedirectUris}
}

// RegisteredRedirectUri returns the address as sent, once it is known to belong to this connector.
func (connectorClientDomain ConnectorClientDomain) RegisteredRedirectUri(
	rawAddress string,
) (ConnectorRedirectUriDomain, error) {
	requested, requestedError := NewConnectorRedirectUriDomain(rawAddress, connectorClientDomain.trustedRedirectUris)
	if requestedError != nil {
		return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriNotRegistered
	}

	for _, registeredAddress := range connectorClientDomain.connectorClient.RedirectUris {
		registered, registeredError := NewConnectorRedirectUriDomain(
			registeredAddress, connectorClientDomain.trustedRedirectUris)
		if registeredError == nil && registered.Matches(requested) {
			return requested, nil
		}
	}

	return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriNotRegistered
}

const (
	connectorRedirectUriCountLimit  = 10
	connectorClientNameLengthLimit  = 128
	unnamedConnectorClientName      = "未命名外掛"
	connectorTokenEndpointAuthNone  = "none"
	connectorAuthorizationCodeGrant = "authorization_code"
	connectorRefreshTokenGrant      = "refresh_token"
	connectorCodeResponseType       = "code"
)

type ConnectorClientRegistrationDomain struct {
	redirectUris []string
	clientName   string
}

func NewConnectorClientRegistrationDomain(
	registrationDto ConnectorClientRegistrationDto, trustedRedirectUris []string,
) (ConnectorClientRegistrationDomain, error) {
	if len(registrationDto.RedirectUris) == 0 ||
		len(registrationDto.RedirectUris) > connectorRedirectUriCountLimit {
		return ConnectorClientRegistrationDomain{}, ErrConnectorRedirectUriInvalid
	}
	for _, redirectUri := range registrationDto.RedirectUris {
		if _, redirectUriError := NewConnectorRedirectUriDomain(redirectUri, trustedRedirectUris); redirectUriError != nil {
			return ConnectorClientRegistrationDomain{}, redirectUriError
		}
	}

	// A connector cannot keep a secret, so any secret-based method is refused rather than silently downgraded.
	if registrationDto.TokenEndpointAuthMethod != "" &&
		registrationDto.TokenEndpointAuthMethod != connectorTokenEndpointAuthNone {
		return ConnectorClientRegistrationDomain{}, ErrConnectorClientMetadataInvalid
	}
	for _, grantType := range registrationDto.GrantTypes {
		if grantType != connectorAuthorizationCodeGrant && grantType != connectorRefreshTokenGrant {
			return ConnectorClientRegistrationDomain{}, ErrConnectorClientMetadataInvalid
		}
	}
	for _, responseType := range registrationDto.ResponseTypes {
		if responseType != connectorCodeResponseType {
			return ConnectorClientRegistrationDomain{}, ErrConnectorClientMetadataInvalid
		}
	}

	clientName := strings.TrimSpace(registrationDto.ClientName)
	if utf8.RuneCountInString(clientName) > connectorClientNameLengthLimit {
		return ConnectorClientRegistrationDomain{}, ErrConnectorClientMetadataInvalid
	}
	if clientName == "" {
		clientName = unnamedConnectorClientName
	}

	return ConnectorClientRegistrationDomain{
		redirectUris: slices.Clone(registrationDto.RedirectUris),
		clientName:   clientName,
	}, nil
}

func (connectorClientRegistrationDomain ConnectorClientRegistrationDomain) ToEntity(
	clientIdentifier string, now time.Time,
) ConnectorClient {
	return ConnectorClient{
		ClientIdentifier: clientIdentifier,
		ClientName:       connectorClientRegistrationDomain.clientName,
		RedirectUris:     connectorClientRegistrationDomain.redirectUris,
		CreatedAt:        now.UTC(),
	}
}
