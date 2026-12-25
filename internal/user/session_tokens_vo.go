package user

import (
	"time"
)

// SessionTokensVo is the access and refresh token pair, kept as one value so neither can be handed out alone.
type SessionTokensVo struct {
	AccessToken  AccessTokenVo
	RefreshToken RefreshTokenVo
	// RefreshTokenExpiresAt is taken from the stored session rather than recomputed.
	RefreshTokenExpiresAt time.Time
}

// ToDto hands both moments out in UTC.
func (sessionTokensVo SessionTokensVo) ToDto() SessionTokensDto {
	return SessionTokensDto{
		AccessToken:           sessionTokensVo.AccessToken.AccessToken,
		ExpiresAt:             sessionTokensVo.AccessToken.ExpiresAt.UTC(),
		RefreshToken:          sessionTokensVo.RefreshToken.Value,
		RefreshTokenExpiresAt: sessionTokensVo.RefreshTokenExpiresAt.UTC(),
	}
}
