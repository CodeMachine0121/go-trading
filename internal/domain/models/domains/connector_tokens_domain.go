package domains

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// ConnectorTokensDomain is a session's token pair as handed to a connector, whose expiry is a number of seconds from the moment it was issued.
type ConnectorTokensDomain struct {
	sessionTokens vo.SessionTokensVo
	issuedAt      time.Time
}

func NewConnectorTokensDomain(sessionTokens vo.SessionTokensVo, issuedAt time.Time) ConnectorTokensDomain {
	return ConnectorTokensDomain{sessionTokens: sessionTokens, issuedAt: issuedAt}
}

func (tokensDomain ConnectorTokensDomain) ToDto() dto.ConnectorTokensDto {
	return dto.ConnectorTokensDto{
		AccessToken:      tokensDomain.sessionTokens.AccessToken.AccessToken,
		TokenType:        "Bearer",
		ExpiresInSeconds: int64(tokensDomain.sessionTokens.AccessToken.ExpiresAt.Sub(tokensDomain.issuedAt).Seconds()),
		RefreshToken:     tokensDomain.sessionTokens.RefreshToken.Value,
	}
}
