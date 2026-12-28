package nullabledecimal_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/utilities/nullabledecimal"
)

func TestPointer_TellsAnAbsentFigureFromZero(t *testing.T) {
	assert.Nil(t, nullabledecimal.Pointer(decimal.NullDecimal{}))

	zero := nullabledecimal.Pointer(decimal.NewNullDecimal(decimal.Zero))
	require.NotNil(t, zero)
	assert.True(t, zero.IsZero())
}
