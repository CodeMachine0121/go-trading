package vo_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

func TestSubmittedDecimalKeepsEveryAmountAMarketCouldUse(t *testing.T) {
	testCases := []struct {
		name string
		text string
	}{
		{name: "zero", text: "0"},
		{name: "a price", text: "61234.56"},
		{name: "a negative rate", text: "-0.0125"},
		{name: "a leading plus", text: "+5"},
		{name: "scientific notation", text: "1.5e-7"},
		{name: "a capital E", text: "2E3"},
		{name: "every digit a stored amount can hold", text: "12345678901234567890.123456789012345678"},
		{name: "forty digits", text: strings.Repeat("9", 40)},
		{name: "forty digits after leading zeros", text: "000" + strings.Repeat("9", 40)},
		{name: "the largest exponent", text: "1e30"},
		{name: "the smallest exponent", text: "1e-30"},
		{name: "thirty decimal places", text: "0." + strings.Repeat("0", 29) + "1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			submittedDecimal, readError := vo.NewSubmittedDecimalVo(testCase.text)

			require.NoError(t, readError)
			assert.Equal(t, decimal.RequireFromString(testCase.text), submittedDecimal.ToDecimal())
		})
	}
}

func TestSubmittedDecimalRefusesANumberTooBigToCalculateWith(t *testing.T) {
	testCases := []struct {
		name string
		text string
	}{
		{name: "a huge exponent", text: "1e100000000"},
		{name: "a huge negative exponent", text: "1e-100000000"},
		{name: "a zero with a huge exponent", text: "0e100000000"},
		{name: "an exponent beyond what a decimal can hold", text: "1e99999999999"},
		{name: "one past the largest exponent", text: "1e31"},
		{name: "one past the smallest exponent", text: "1e-31"},
		{name: "an exponent pushed out by decimal places", text: "1.5e-30"},
		{name: "forty-one digits", text: strings.Repeat("9", 41)},
		{name: "forty-one digits around the point", text: strings.Repeat("9", 21) + "." + strings.Repeat("9", 20)},
		{name: "forty-one digits behind a sign", text: "-" + strings.Repeat("9", 41)},
		{name: "forty-one digits with an exponent", text: strings.Repeat("9", 41) + "e5"},
		{name: "forty-one digits with an exponent beyond what a decimal can hold", text: strings.Repeat("9", 41) + "e99999999999"},
		{name: "thirty-one decimal places", text: "0." + strings.Repeat("0", 30) + "1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, readError := vo.NewSubmittedDecimalVo(testCase.text)

			require.ErrorIs(t, readError, vo.ErrSubmittedDecimalOutOfRange)
			assert.Equal(t, "數字位數超出可接受的範圍：有效數字最多 40 位，10 的次方須介於 -30 到 30 之間", readError.Error())
		})
	}
}

// Text that is no number is no number at any length: only digits can be too many.
func TestSubmittedDecimalSaysThatLongTextIsNoNumber(t *testing.T) {
	testCases := []struct {
		name string
		text string
	}{
		{name: "fifteen Chinese characters, over forty bytes", text: strings.Repeat("價", 15)},
		{name: "forty-one letters", text: strings.Repeat("a", 41)},
		{name: "forty-one digits with a letter at the end", text: strings.Repeat("9", 41) + "x"},
		{name: "a letter between forty-one digits", text: strings.Repeat("9", 21) + "x" + strings.Repeat("9", 20)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, readError := vo.NewSubmittedDecimalVo(testCase.text)
			require.EqualError(t, readError, "can't convert "+testCase.text+" to decimal")

			decodeError := json.Unmarshal([]byte(`"`+testCase.text+`"`), &vo.SubmittedDecimalVo{})
			require.EqualError(t, decodeError,
				"error decoding string '"+testCase.text+"': can't convert "+testCase.text+" to decimal")
		})
	}
}

// The words are those a shorter text of the same kind gets, and they repeat all of what was sent.
func TestSubmittedDecimalSaysWhyLongTextIsNoNumber(t *testing.T) {
	testCases := []struct {
		name   string
		text   string
		short  string
		reason string
	}{
		{name: "letters that hold an e", text: strings.Repeat("a", 41) + "end", short: "aend", reason: ": exponent is not numeric"},
		{name: "digits with letters as the exponent", text: strings.Repeat("9", 41) + "eabc", short: "9eabc",
			reason: ": exponent is not numeric"},
		{name: "digits with an empty exponent", text: strings.Repeat("9", 41) + "e", short: "9e", reason: ": exponent is not numeric"},
		{name: "letters with an exponent", text: strings.Repeat("a", 41) + "e5"},
		{name: "a repeated sign", text: "+++" + strings.Repeat("9", 41), short: "+++9"},
		{name: "two different signs", text: "+-" + strings.Repeat("9", 41), short: "+-9"},
		{name: "a sign behind the digits", text: strings.Repeat("9", 41) + "-", short: "9-"},
		{name: "a second point", text: strings.Repeat("9", 41) + ".1.2", short: "9.1.2", reason: ": too many .s"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, readError := vo.NewSubmittedDecimalVo(testCase.text)
			require.EqualError(t, readError, "can't convert "+testCase.text+" to decimal"+testCase.reason)

			if testCase.short != "" {
				_, shortError := vo.NewSubmittedDecimalVo(testCase.short)
				require.EqualError(t, shortError, "can't convert "+testCase.short+" to decimal"+testCase.reason)
			}
		})
	}
}

// What a caller could send before the limits existed must read, and be refused, exactly as a plain decimal is.
func TestSubmittedDecimalReadsJSONAsAPlainDecimalDoes(t *testing.T) {
	type plainAmounts struct {
		Amount   decimal.Decimal     `json:"amount"`
		Optional decimal.NullDecimal `json:"optional"`
		Pointer  *decimal.Decimal    `json:"pointer"`
		List     []decimal.Decimal   `json:"list"`
	}
	type submittedAmounts struct {
		Amount   vo.SubmittedDecimalVo         `json:"amount"`
		Optional vo.OptionalSubmittedDecimalVo `json:"optional"`
		Pointer  vo.OptionalSubmittedDecimalVo `json:"pointer"`
		List     vo.SubmittedDecimalsVo        `json:"list"`
	}

	for _, body := range []string{
		`{}`,
		`{"amount":null,"optional":null,"pointer":null,"list":null}`,
		`{"amount":1.50,"optional":2,"pointer":3e2,"list":[]}`,
		`{"amount":"1.50","optional":"0","pointer":"0","list":["1",2,null]}`,
		`{"amount":""}`, `{"amount":"abc"}`, `{"amount":" 1"}`, `{"amount":"1e"}`, `{"amount":"1.2.3"}`,
		`{"amount":true}`, `{"amount":{}}`, `{"amount":[1]}`,
		`{"optional":""}`, `{"optional":"2%"}`, `{"pointer":"abc"}`, `{"list":["abc"]}`,
	} {
		t.Run(body, func(t *testing.T) {
			plain, submitted := plainAmounts{}, submittedAmounts{}

			plainError := json.Unmarshal([]byte(body), &plain)
			submittedError := json.Unmarshal([]byte(body), &submitted)

			if plainError != nil {
				require.EqualError(t, submittedError, plainError.Error())
				return
			}
			require.NoError(t, submittedError)
			assert.Equal(t, plain, plainAmounts{
				Amount:   submitted.Amount.ToDecimal(),
				Optional: submitted.Optional.ToNullDecimal(),
				Pointer:  submitted.Pointer.ToDecimalPointer(),
				List:     submitted.List.ToDecimals(),
			})
		})
	}
}
