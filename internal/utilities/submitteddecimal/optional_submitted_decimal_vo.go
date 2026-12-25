package submitteddecimal

import "github.com/shopspring/decimal"

// OptionalSubmittedDecimalVo is a SubmittedDecimalVo that tells one left out, or given as null, from zero.
type OptionalSubmittedDecimalVo struct {
	submitted SubmittedDecimalVo
	isGiven   bool
}

func (optionalDecimalVo OptionalSubmittedDecimalVo) ToNullDecimal() decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: optionalDecimalVo.submitted.ToDecimal(), Valid: optionalDecimalVo.isGiven}
}

// ToDecimalPointer is nil when no number was given.
func (optionalDecimalVo OptionalSubmittedDecimalVo) ToDecimalPointer() *decimal.Decimal {
	if !optionalDecimalVo.isGiven {
		return nil
	}

	return new(optionalDecimalVo.submitted.ToDecimal())
}

// UnmarshalJSON accepts what SubmittedDecimalVo accepts.
func (optionalDecimalVo *OptionalSubmittedDecimalVo) UnmarshalJSON(data []byte) error {
	readDecimalVo := OptionalSubmittedDecimalVo{isGiven: string(data) != "null"}
	if readError := readDecimalVo.submitted.UnmarshalJSON(data); readError != nil {
		return readError
	}
	*optionalDecimalVo = readDecimalVo

	return nil
}
