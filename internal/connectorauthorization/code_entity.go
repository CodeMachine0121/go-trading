package connectorauthorization

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// ConnectorAuthorizationCode stores only the code's digest; SessionChainID is empty until the code is exchanged, then names the chain torn down if the code is replayed.
type ConnectorAuthorizationCode struct {
	ID                        uint      `gorm:"column:id;primaryKey"`
	CodeDigest                string    `gorm:"column:code_digest;size:64;not null;uniqueIndex:idx_connector_authorization_codes_code_digest"`
	UserID                    uint      `gorm:"column:user_id;not null;index:idx_ConnectorAuthorizationCodes_user_id"`
	ConnectorClientIdentifier string    `gorm:"column:connector_client_identifier;size:64;not null;index:idx_ConnectorAuthorizationCodes_connector_client_identifier"`
	RedirectUri               string    `gorm:"column:redirect_uri;size:2048;not null"`
	CodeChallenge             string    `gorm:"column:code_challenge;size:128;not null"`
	Resource                  string    `gorm:"column:resource;size:2048;not null;default:''"`
	ExpiresAt                 time.Time `gorm:"column:expires_at;type:timestamptz;not null"`
	SessionChainID            string    `gorm:"column:session_chain_id;size:64;not null;default:''"`
	CreatedAt                 time.Time `gorm:"column:created_at;type:timestamptz;not null"`

	// Owner cascades so a code never outlives its user; it is never filled.
	Owner user.User `gorm:"foreignKey:UserID;constraint:fk_Users_connector_authorization_codes,OnDelete:CASCADE"`
}

func (connectorAuthorizationCode ConnectorAuthorizationCode) TableName() string {
	return "ConnectorAuthorizationCodes"
}

func (connectorAuthorizationCode ConnectorAuthorizationCode) ToDomain() ConnectorAuthorizationCodeDomain {
	return ConnectorAuthorizationCodeDomain{authorizationCode: connectorAuthorizationCode}
}
