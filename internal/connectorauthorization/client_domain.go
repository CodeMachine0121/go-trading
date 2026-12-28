package connectorauthorization

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// ConnectorClientDomain decides which addresses a registered connector may be sent back to.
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
func (c ConnectorClientDomain) RegisteredRedirectUri(
	rawAddress string,
) (ConnectorRedirectUriDomain, error) {
	requested, err := NewConnectorRedirectUriDomain(rawAddress, c.trustedRedirectUris)
	if err != nil {
		return ConnectorRedirectUriDomain{}, ErrConnectorRedirectUriNotRegistered
	}

	for _, registeredAddress := range c.connectorClient.RedirectUris {
		registered, registeredError := NewConnectorRedirectUriDomain(
			registeredAddress, c.trustedRedirectUris)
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

// ConnectorClientRegistrationDomain is a registration that passed every rule; it only accepts connectors that hold no
// secret.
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
		if _, err := NewConnectorRedirectUriDomain(redirectUri, trustedRedirectUris); err != nil {
			return ConnectorClientRegistrationDomain{}, err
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

func (c ConnectorClientRegistrationDomain) ToEntity(
	clientIdentifier string, now time.Time,
) ConnectorClient {
	return ConnectorClient{
		ClientIdentifier: clientIdentifier,
		ClientName:       c.clientName,
		RedirectUris:     c.redirectUris,
		CreatedAt:        now.UTC(),
	}
}
