package user

import "time"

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

// SessionLifetimesVo holds the access and refresh token lifetimes together because they must be chosen as one decision.
type SessionLifetimesVo struct {
	AccessToken  time.Duration
	RefreshToken time.Duration
}

// AccessTokenVo is an issued token paired with its expiry, so the expiry is never left to be guessed.
type AccessTokenVo struct {
	AccessToken string
	ExpiresAt   time.Time
}

// AccessTokenClaimsVo is what an access token asserts; Audience and ConnectorClientIdentifier are both empty for web sign-ins.
type AccessTokenClaimsVo struct {
	UserID                    uint
	Audience                  string
	ConnectorClientIdentifier string
	ExpiresAt                 time.Time
}

// BelongsToConnector takes either mark as enough.
func (accessTokenClaimsVo AccessTokenClaimsVo) BelongsToConnector() bool {
	return accessTokenClaimsVo.Audience != "" || accessTokenClaimsVo.ConnectorClientIdentifier != ""
}

// RefreshTokenVo pairs a freshly minted refresh token with its stored digest; the token cannot be recovered from the digest afterwards.
type RefreshTokenVo struct {
	Value  string
	Digest string
}

// OpaqueIdentifierVo pairs a freshly minted identifier with its digest; the identifier cannot be recovered from the digest afterwards.
type OpaqueIdentifierVo struct {
	Value  string
	Digest string
}
