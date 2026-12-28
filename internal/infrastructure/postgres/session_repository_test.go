package postgres

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// The index name is repeated because struct tags cannot hold constants.
func TestTheDigestIndexTheRepositoryReliesOnIsTheOneTheEntityDeclares(t *testing.T) {
	digestField, found := reflect.TypeFor[user.Session]().FieldByName("RefreshTokenDigest")
	require.True(t, found, "the entity has no RefreshTokenDigest field to carry the index")

	assert.Contains(t, digestField.Tag.Get("gorm"),
		"uniqueIndex:"+SessionRefreshTokenDigestIndex)
}
