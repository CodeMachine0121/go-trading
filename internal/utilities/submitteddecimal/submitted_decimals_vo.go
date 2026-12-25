package submitteddecimal

import "github.com/shopspring/decimal"

// SubmittedDecimalsVo is a list of numbers somebody outside the system wrote.
type SubmittedDecimalsVo []SubmittedDecimalVo

// ToDecimals keeps a list left out (nil) apart from an empty one.
func (submittedDecimalsVo SubmittedDecimalsVo) ToDecimals() []decimal.Decimal {
	if submittedDecimalsVo == nil {
		return nil
	}

	decimals := make([]decimal.Decimal, 0, len(submittedDecimalsVo))
	for _, submittedDecimalVo := range submittedDecimalsVo {
		decimals = append(decimals, submittedDecimalVo.ToDecimal())
	}

	return decimals
}
