package user

import "time"

// Session is one sign-in on one device; it exists because access tokens are stateless and cannot be revoked on their own.
type Session struct {
	ID     uint `gorm:"column:id;primaryKey"`
	UserID uint `gorm:"column:user_id;not null;index:idx_Sessions_user_id"`
	// ChainID is shared by every session one sign-in has been renewed into, so ending the chain is one query.
	ChainID string `gorm:"column:chain_id;size:64;not null;index:idx_Sessions_chain_id"`
	// RefreshTokenDigest is unsalted so the row can be looked up by it; see RandomRefreshTokenProxy for why that is safe.
	RefreshTokenDigest string    `gorm:"column:refresh_token_digest;size:64;not null;uniqueIndex:idx_sessions_refresh_token_digest"`
	ExpiresAt          time.Time `gorm:"column:expires_at;type:timestamptz;not null"`
	// RevokedAt nil means the session is still valid.
	RevokedAt *time.Time `gorm:"column:revoked_at;type:timestamptz"`
	CreatedAt time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	// ConnectorClientIdentifier and Audience are empty for web sign-ins.
	ConnectorClientIdentifier string `gorm:"column:connector_client_identifier;size:64;not null;default:''"`
	Audience                  string `gorm:"column:audience;size:2048;not null;default:''"`
}

func (session Session) TableName() string {
	return "Sessions"
}

func (session Session) ToDomain() SessionDomain {
	return SessionDomain{session: session}
}
