package connectorauthorization

import "github.com/CodeMachine0121/go-trading/internal/user"

// ConnectorTokenRequest is the form body of the OAuth token endpoint; which fields matter depends on the grant type.
type ConnectorTokenRequest struct {
	GrantType        string `form:"grant_type"`
	Code             string `form:"code"`
	RedirectUri      string `form:"redirect_uri"`
	ClientIdentifier string `form:"client_id"`
	CodeVerifier     string `form:"code_verifier"`
	RefreshToken     string `form:"refresh_token"`
}

func (connectorTokenRequest ConnectorTokenRequest) ToCodeExchangeDto() ConnectorAuthorizationCodeExchangeDto {
	return ConnectorAuthorizationCodeExchangeDto{
		Code:             connectorTokenRequest.Code,
		RedirectUri:      connectorTokenRequest.RedirectUri,
		ClientIdentifier: connectorTokenRequest.ClientIdentifier,
		CodeVerifier:     connectorTokenRequest.CodeVerifier,
	}
}

func (connectorTokenRequest ConnectorTokenRequest) ToRenewalDto() user.SessionRenewalDto {
	return user.SessionRenewalDto{
		RefreshToken:              connectorTokenRequest.RefreshToken,
		ConnectorClientIdentifier: connectorTokenRequest.ClientIdentifier,
	}
}

// AccessTokenIntrospectionRequest is the RFC 7662 form body.
type AccessTokenIntrospectionRequest struct {
	Token string `form:"token"`
}
