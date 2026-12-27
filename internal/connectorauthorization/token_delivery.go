package connectorauthorization

// ConnectorTokenRequest is the form body of the OAuth token endpoint; which fields matter depends on the grant type.
type ConnectorTokenRequest struct {
	GrantType        string `form:"grant_type"`
	Code             string `form:"code"`
	RedirectUri      string `form:"redirect_uri"`
	ClientIdentifier string `form:"client_id"`
	CodeVerifier     string `form:"code_verifier"`
	RefreshToken     string `form:"refresh_token"`
}

func (connectorTokenRequest ConnectorTokenRequest) ToGrantDto() ConnectorTokenGrantDto {
	return ConnectorTokenGrantDto(connectorTokenRequest)
}

// AccessTokenIntrospectionRequest is the RFC 7662 form body.
type AccessTokenIntrospectionRequest struct {
	Token string `form:"token"`
}
