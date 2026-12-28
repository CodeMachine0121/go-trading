package postgres

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// The index name is repeated because struct tags cannot hold constants.
func TestTheEmailIndexTheRepositoryBlamesIsTheOneTheEntityDeclares(t *testing.T) {
	emailField, found := reflect.TypeFor[user.User]().FieldByName("Email")
	require.True(t, found, "the entity has no Email field to carry the index")

	assert.Contains(t, emailField.Tag.Get("gorm"), "uniqueIndex:"+UserEmailIndex)
}
