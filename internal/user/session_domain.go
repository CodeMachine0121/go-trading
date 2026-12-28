package user

import (
	"errors"
	"time"
)

// ErrSessionNotFound never reaches a caller: renewing maps it to ErrAuthenticationRequired and sign-out treats it as success.
var ErrSessionNotFound = errors.New("session not found")

// ErrSessionAlreadyRotated reports the write-time check that a renewal proof works once, since two concurrent renewals can both read a valid session; callers treat it as proof reuse.
var ErrSessionAlreadyRotated = errors.New("session already rotated")

// SessionDomain keeps "revoked" and "expired" separate because presenting a revoked session means a copied renewal proof and the whole chain must be torn down.
type SessionDomain struct {
	session Session
}

// IsRevoked covers renewal, sign-out and chain teardown.
func (sessionDomain SessionDomain) IsRevoked() bool {
	return sessionDomain.session.RevokedAt != nil
}

// IsExpired treats the expiry instant itself as past.
func (sessionDomain SessionDomain) IsExpired(now time.Time) bool {
	return !now.Before(sessionDomain.session.ExpiresAt)
}

func (sessionDomain SessionDomain) ID() uint {
	return sessionDomain.session.ID
}

func (sessionDomain SessionDomain) UserID() uint {
	return sessionDomain.session.UserID
}

// ChainID identifies the sign-in; ending a chain is what both sign-out and reuse detection come down to.
func (sessionDomain SessionDomain) ChainID() string {
	return sessionDomain.session.ChainID
}

// Renewed restarts the expiry from now rather than carrying it forward, so an active session never needs re-sign-in but an idle one does.
func (sessionDomain SessionDomain) Renewed(
	refreshTokenDigest string, now time.Time, lifetime time.Duration,
) Session {
	return Session{
		UserID:                    sessionDomain.session.UserID,
		ChainID:                   sessionDomain.session.ChainID,
		RefreshTokenDigest:        refreshTokenDigest,
		ExpiresAt:                 now.Add(lifetime).UTC(),
		ConnectorClientIdentifier: sessionDomain.session.ConnectorClientIdentifier,
		Audience:                  sessionDomain.session.Audience,
	}
}

// IsHeldBy is true only for the channel that opened the session: web renewals pass an empty identifier.
func (sessionDomain SessionDomain) IsHeldBy(connectorClientIdentifier string) bool {
	return sessionDomain.session.ConnectorClientIdentifier == connectorClientIdentifier
}

// IsConnectorWithoutAudience is a connector chain opened before a resource was required; renewing it would mint a token indistinguishable from a web one.
func (sessionDomain SessionDomain) IsConnectorWithoutAudience() bool {
	return sessionDomain.session.ConnectorClientIdentifier != "" && sessionDomain.session.Audience == ""
}

// CheckRenewalBy refuses without a word on why; none of its reasons is proof of theft, so the chain is left to expire.
// It expects a session that has not been revoked: that one is theft, and its chain has to be torn down.
func (sessionDomain SessionDomain) CheckRenewalBy(connectorClientIdentifier string, now time.Time) error {
	if !sessionDomain.IsHeldBy(connectorClientIdentifier) ||
		sessionDomain.IsConnectorWithoutAudience() ||
		sessionDomain.IsExpired(now) {
		return ErrAuthenticationRequired
	}

	return nil
}

func (sessionDomain SessionDomain) ToAccessTokenClaims(expiresAt time.Time) AccessTokenClaimsVo {
	return AccessTokenClaimsVo{
		UserID:                    sessionDomain.session.UserID,
		Audience:                  sessionDomain.session.Audience,
		ConnectorClientIdentifier: sessionDomain.session.ConnectorClientIdentifier,
		ExpiresAt:                 expiresAt,
	}
}
