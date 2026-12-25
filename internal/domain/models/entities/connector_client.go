package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// ConnectorClient holds no secret: connectors run on the user's own machine and could not keep one.
type ConnectorClient struct {
	ID                    uint                            `gorm:"column:id;primaryKey"`
	ClientIdentifier      string                          `gorm:"column:client_identifier;size:64;not null;uniqueIndex:idx_connector_clients_client_identifier"`
	ClientName            string                          `gorm:"column:client_name;size:512;not null"`
	RedirectUris          []string                        `gorm:"column:redirect_uris;serializer:json;type:jsonb;not null"`
	CreatedAt             time.Time                       `gorm:"column:created_at;type:timestamptz;not null"`
	AuthorizationRequests []ConnectorAuthorizationRequest `gorm:"foreignKey:ConnectorClientIdentifier;references:ClientIdentifier;constraint:fk_ConnectorClients_authorization_requests,OnDelete:CASCADE"`
	AuthorizationCodes    []ConnectorAuthorizationCode    `gorm:"foreignKey:ConnectorClientIdentifier;references:ClientIdentifier;constraint:fk_ConnectorClients_authorization_codes,OnDelete:CASCADE"`
}

func (connectorClient ConnectorClient) TableName() string {
	return "ConnectorClients"
}

func (connectorClient ConnectorClient) ToDto() dto.ConnectorClientDto {
	return dto.ConnectorClientDto{
		ClientIdentifier:         connectorClient.ClientIdentifier,
		ClientName:               connectorClient.ClientName,
		RedirectUris:             connectorClient.RedirectUris,
		GrantTypes:               []string{"authorization_code", "refresh_token"},
		ResponseTypes:            []string{"code"},
		TokenEndpointAuthMethod:  "none",
		ClientIdentifierIssuedAt: connectorClient.CreatedAt.Unix(),
	}
}
