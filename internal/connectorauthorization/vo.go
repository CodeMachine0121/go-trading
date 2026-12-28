package connectorauthorization

import (
	"net/url"
	"time"
)

// ConnectorAuthorizationPolicyVo takes public addresses from configuration because the proxies in front rewrite the
// scheme.
type ConnectorAuthorizationPolicyVo struct {
	PublicBaseUrl   string
	FrontendBaseUrl string
	RequestLifetime time.Duration
	CodeLifetime    time.Duration
	// TrustedRedirectUris are the trusted https exact callbacks and /* path prefix rules hosted connectors may
	// register; loopback addresses need no listing.
	TrustedRedirectUris []string
}

func (c ConnectorAuthorizationPolicyVo) ToServerMetadataDto() ConnectorAuthorizationServerMetadataDto {
	base := c.PublicBaseUrl

	return ConnectorAuthorizationServerMetadataDto{
		Issuer:                            base,
		AuthorizationEndpoint:             base + "/oauth/authorize",
		TokenEndpoint:                     base + "/oauth/token",
		RegistrationEndpoint:              base + "/oauth/register",
		IntrospectionEndpoint:             base + "/oauth/introspection",
		ResponseTypesSupported:            []string{"code"},
		GrantTypesSupported:               []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:     []string{"S256"},
		TokenEndpointAuthMethodsSupported: []string{"none"},
	}
}

// ConsentRedirect is the front end page where the user decides on the request.
func (c ConnectorAuthorizationPolicyVo) ConsentRedirect(
	requestIdentifier string,
) ConnectorAuthorizationRedirectDto {
	return ConnectorAuthorizationRedirectDto{
		RedirectTo: c.FrontendBaseUrl +
			"/connector-authorization?" + url.Values{"request": {requestIdentifier}}.Encode(),
	}
}
