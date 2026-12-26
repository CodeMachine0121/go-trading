package connectorauthorization

import "time"

// ConnectorAuthorizationRequest waits for the user's decision; RedirectUri is kept exactly as the connector sent it.
type ConnectorAuthorizationRequest struct {
	ID                        uint       `gorm:"column:id;primaryKey"`
	RequestIdentifier         string     `gorm:"column:request_identifier;size:64;not null;uniqueIndex:idx_connector_authorization_requests_request_identifier"`
	ConnectorClientIdentifier string     `gorm:"column:connector_client_identifier;size:64;not null;index:idx_ConnectorAuthorizationRequests_connector_client_identifier"`
	RedirectUri               string     `gorm:"column:redirect_uri;size:2048;not null"`
	CodeChallenge             string     `gorm:"column:code_challenge;size:128;not null"`
	State                     string     `gorm:"column:state;size:2048;not null;default:''"`
	Resource                  string     `gorm:"column:resource;size:2048;not null;default:''"`
	ExpiresAt                 time.Time  `gorm:"column:expires_at;type:timestamptz;not null"`
	DecidedAt                 *time.Time `gorm:"column:decided_at;type:timestamptz"`
	CreatedAt                 time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
}

func (connectorAuthorizationRequest ConnectorAuthorizationRequest) TableName() string {
	return "ConnectorAuthorizationRequests"
}
