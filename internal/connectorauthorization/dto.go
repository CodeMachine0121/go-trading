package connectorauthorization

import "time"

// ConnectorAuthorizationServerMetadataDto is the RFC 8414 document, hence snake_case.
type ConnectorAuthorizationServerMetadataDto struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	IntrospectionEndpoint             string   `json:"introspection_endpoint"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

// ConnectorAuthorizationStartDto carries the query of an OAuth 2.1 authorization request as it was sent.
type ConnectorAuthorizationStartDto struct {
	ResponseType        string
	ClientIdentifier    string
	RedirectUri         string
	CodeChallenge       string
	CodeChallengeMethod string
	State               string
	Resource            string
}

// ConnectorAuthorizationRequestDto is what the person is shown before deciding.
type ConnectorAuthorizationRequestDto struct {
	ClientName string    `json:"clientName"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// ConnectorAuthorizationRedirectDto is where the browser goes next.
type ConnectorAuthorizationRedirectDto struct {
	RedirectTo string `json:"redirectTo"`
}
