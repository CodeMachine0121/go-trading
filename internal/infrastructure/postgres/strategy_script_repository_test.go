package postgres

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// The index name is repeated because struct tags cannot hold constants.
func TestStrategyScriptRepository_BlamesTheNameIndexTheEntityDeclares(t *testing.T) {
	nameField, found := reflect.TypeFor[strategyscript.StrategyScript]().FieldByName("Name")
	require.True(t, found, "the entity has no Name field to carry the index")

	assert.Contains(t, nameField.Tag.Get("gorm"), "uniqueIndex:"+StrategyScriptNameIndex)
}
