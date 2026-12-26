package persistence_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// The cascades are declared in the schema, so nothing in Go has to remember to clear what a user owned.
func TestDeletingAUserDeletesWhatOnlyThatUserOwned(t *testing.T) {
	database := newTestDatabase(t)
	leaving := aDeliveryOwner(t, database, "leaving@example.com")
	staying := aDeliveryOwner(t, database, "staying@example.com")
	aStoredConnectorClient(t, database, "client-A")
	for _, user := range []user.User{leaving, staying} {
		delivery := deliveryOf(user.ID, "sealed", "1234", "987654")
		require.NoError(t, database.Create(&delivery).Error)
		tradingKey := aTradingKeyOf(user.ID, "abcd", true, false)
		require.NoError(t, database.Create(&tradingKey).Error)
		authorizationCode := anAuthorizationCodeFor(user.ID, "digest-of-"+user.Email)
		require.NoError(t, database.Create(&authorizationCode).Error)
		backtestRun := aQueuedBacktestRun(user.ID, 0)
		require.NoError(t, database.Create(&backtestRun).Error)
	}

	require.NoError(t, database.Delete(&user.User{}, leaving.ID).Error)

	owned := []struct {
		name        string
		entity      any
		ownerColumn string
	}{
		{"telegram delivery", &telegramdelivery.TelegramDelivery{}, "user_id"},
		{"binance trading key", &binancetradingkey.BinanceTradingKey{}, "user_id"},
		{"connector authorization code", &connectorauthorization.ConnectorAuthorizationCode{}, "user_id"},
		{"backtest run", &entities.BacktestRun{}, "owner_id"},
	}
	for _, testCase := range owned {
		t.Run(testCase.name, func(t *testing.T) {
			ownerIDs := []uint{}
			require.NoError(t, database.Model(testCase.entity).Pluck(testCase.ownerColumn, &ownerIDs).Error)

			assert.Equal(t, []uint{staying.ID}, ownerIDs)
		})
	}
}
