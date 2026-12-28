package connectorauthorization

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorTokensDomain is a session's token pair as handed to a connector, whose expiry is a number of seconds from
// the moment it was issued.
type ConnectorTokensDomain struct {
	sessionTokens user.SessionTokensVo
	issuedAt      time.Time
}

func NewConnectorTokensDomain(sessionTokens user.SessionTokensVo, issuedAt time.Time) ConnectorTokensDomain {
	return ConnectorTokensDomain{sessionTokens: sessionTokens, issuedAt: issuedAt}
}

func (c ConnectorTokensDomain) ToDto() ConnectorTokensDto {
	return ConnectorTokensDto{
		AccessToken:      c.sessionTokens.AccessToken.AccessToken,
		TokenType:        "Bearer",
		ExpiresInSeconds: int64(c.sessionTokens.AccessToken.ExpiresAt.Sub(c.issuedAt).Seconds()),
		RefreshToken:     c.sessionTokens.RefreshToken.Value,
	}
}
