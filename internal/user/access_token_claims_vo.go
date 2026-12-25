package user

import "time"

// AccessTokenClaimsVo is what an access token asserts; Audience and ConnectorClientIdentifier are both empty for web sign-ins.
type AccessTokenClaimsVo struct {
	UserID                    uint
	Audience                  string
	ConnectorClientIdentifier string
	ExpiresAt                 time.Time
}
