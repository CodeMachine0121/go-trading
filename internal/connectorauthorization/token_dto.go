package connectorauthorization

// ConnectorTokensDto is the OAuth token response, hence snake_case.
type ConnectorTokensDto struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	ExpiresInSeconds int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
}

// AccessTokenIntrospectionDto follows RFC 7662; an inactive answer carries nothing but active=false.
type AccessTokenIntrospectionDto struct {
	Active    bool    `json:"active"`
	Subject   *string `json:"sub,omitempty"`
	Audience  *string `json:"aud,omitempty"`
	ExpiresAt *int64  `json:"exp,omitempty"`
}
