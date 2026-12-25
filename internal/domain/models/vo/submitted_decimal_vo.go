package vo

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// Every amount is stored as numeric(38,18): at most 38 digits, 18 of them after the point. Both limits leave room above
// that, and an amount inside them is always cheap to calculate with.
const (
	submittedDecimalMaximumDigits   = 40
	submittedDecimalMaximumExponent = 30
)

// ErrSubmittedDecimalOutOfRange refuses a number too long, too large or too small to be a price, quantity or fee.
var ErrSubmittedDecimalOutOfRange = fmt.Errorf(
	"數字位數超出可接受的範圍：有效數字最多 %d 位，10 的次方須介於 -%d 到 %d 之間",
	submittedDecimalMaximumDigits, submittedDecimalMaximumExponent, submittedDecimalMaximumExponent)

// SubmittedDecimalVo is a number somebody outside the system wrote. A few characters such as 1e100000000 name a number
// whose first comparison takes many seconds, so every such text becomes a decimal here, where its size is checked before
// anything calculates with it.
type SubmittedDecimalVo struct {
	value decimal.Decimal
}

// NewSubmittedDecimalVo returns ErrSubmittedDecimalOutOfRange for a number that is too big to accept, and another error
// for text that is no number.
func NewSubmittedDecimalVo(text string) (SubmittedDecimalVo, error) {
	mantissa, exponent := text, "0"
	if exponentIndex := strings.IndexAny(text, "eE"); exponentIndex >= 0 {
		mantissa, exponent = text[:exponentIndex], text[exponentIndex+1:]
	}

	significantDigits := strings.TrimLeft(strings.TrimLeft(mantissa, "+-"), "0.")
	if len(significantDigits)-strings.Count(significantDigits, ".") > submittedDecimalMaximumDigits {
		// Only digits can be too many. The words are those a shorter text gets from the decimal library, which is not
		// asked here because it would read all of a text that has no limit.
		if strings.TrimLeft(mantissa, "+-.0123456789") != "" {
			return SubmittedDecimalVo{}, fmt.Errorf("can't convert %s to decimal", mantissa)
		}

		return SubmittedDecimalVo{}, ErrSubmittedDecimalOutOfRange
	}
	if _, exponentError := strconv.ParseInt(exponent, 10, 32); errors.Is(exponentError, strconv.ErrRange) {
		return SubmittedDecimalVo{}, ErrSubmittedDecimalOutOfRange
	}

	value, parseError := decimal.NewFromString(text)
	if parseError != nil {
		return SubmittedDecimalVo{}, parseError
	}
	if value.Exponent() > submittedDecimalMaximumExponent || value.Exponent() < -submittedDecimalMaximumExponent {
		return SubmittedDecimalVo{}, ErrSubmittedDecimalOutOfRange
	}

	return SubmittedDecimalVo{value: value}, nil
}

func (submittedDecimalVo SubmittedDecimalVo) ToDecimal() decimal.Decimal {
	return submittedDecimalVo.value
}

// UnmarshalJSON reads a JSON number or a quoted one; null leaves the number at zero, as leaving it out does.
func (submittedDecimalVo *SubmittedDecimalVo) UnmarshalJSON(data []byte) error {
	text := string(data)
	if text == "null" {
		return nil
	}
	if len(text) > 2 && strings.HasPrefix(text, `"`) && strings.HasSuffix(text, `"`) {
		text = text[1 : len(text)-1]
	}

	readDecimalVo, readError := NewSubmittedDecimalVo(text)
	if errors.Is(readError, ErrSubmittedDecimalOutOfRange) {
		return readError
	}
	if readError != nil {
		return fmt.Errorf("error decoding string '%s': %w", text, readError)
	}
	*submittedDecimalVo = readDecimalVo

	return nil
}
