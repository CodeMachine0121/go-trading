// Package nullabledecimal turns a nullable column's figure into the shape an answer carries it in.
package nullabledecimal

import "github.com/shopspring/decimal"

// Pointer returns nil for an absent figure so it is not confused with a real zero.
func Pointer(stored decimal.NullDecimal) *decimal.Decimal {
	if !stored.Valid {
		return nil
	}

	figure := stored.Decimal

	return &figure
}
