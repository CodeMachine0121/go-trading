package connectorauthorization

import "github.com/CodeMachine0121/go-trading/internal/user"

// ConnectorTokenGrantDto is what a connector offers in return for tokens; which fields matter depends on the grant
// type.
type ConnectorTokenGrantDto struct {
	GrantType        string
	Code             string
	RedirectUri      string
	ClientIdentifier string
	CodeVerifier     string
	RefreshToken     string
}

func (c ConnectorTokenGrantDto) ToCodeExchangeDto() ConnectorAuthorizationCodeExchangeDto {
	return ConnectorAuthorizationCodeExchangeDto{
		Code:             c.Code,
		RedirectUri:      c.RedirectUri,
		ClientIdentifier: c.ClientIdentifier,
		CodeVerifier:     c.CodeVerifier,
	}
}

func (c ConnectorTokenGrantDto) ToRenewalDto() user.SessionRenewalDto {
	return user.SessionRenewalDto{
		RefreshToken:              c.RefreshToken,
		ConnectorClientIdentifier: c.ClientIdentifier,
	}
}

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
