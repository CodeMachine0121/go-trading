package persistence

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
)

type ConnectorClientRepository struct {
	database *gorm.DB
}

func NewConnectorClientRepository(database *gorm.DB) *ConnectorClientRepository {
	return &ConnectorClientRepository{database: database}
}

func (connectorClientRepository *ConnectorClientRepository) Save(
	executionContext context.Context, connectorClient connectorauthorization.ConnectorClient,
) (connectorauthorization.ConnectorClient, error) {
	result := connectorClientRepository.database.WithContext(executionContext).Create(&connectorClient)
	if result.Error != nil {
		return connectorauthorization.ConnectorClient{}, fmt.Errorf("save connector client: %w", result.Error)
	}

	return connectorClient, nil
}

func (connectorClientRepository *ConnectorClientRepository) FindOneByClientIdentifier(
	executionContext context.Context, clientIdentifier string,
) (connectorauthorization.ConnectorClient, error) {
	connectorClient := connectorauthorization.ConnectorClient{}

	result := connectorClientRepository.database.WithContext(executionContext).
		Where(clause.Eq{Column: "client_identifier", Value: clientIdentifier}).
		First(&connectorClient)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return connectorauthorization.ConnectorClient{}, connectorauthorization.ErrConnectorClientNotFound
	}
	if result.Error != nil {
		return connectorauthorization.ConnectorClient{}, fmt.Errorf("find connector client: %w", result.Error)
	}

	return connectorClient, nil
}
