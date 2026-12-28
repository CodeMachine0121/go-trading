package bearerheader

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAccessToken(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		expectedToken string
	}{
		{"the usual spelling", "Bearer a-token", "a-token"},
		{"lower case", "bearer a-token", "a-token"},
		{"upper case", "BEARER a-token", "a-token"},
		{"mixed case", "bEaReR a-token", "a-token"},
		{"the token keeps its case", "Bearer A-Token", "A-Token"},
		{"white space around the token", "Bearer \t  a-token \t ", "a-token"},
		{"Unicode white space around the token", "Bearer \u00a0\u3000a-token\u2003\u0085", "a-token"},
		{"white space inside the token stays", "Bearer a token\tof parts", "a token\tof parts"},
		{"a character without width is no white space", "Bearer \u200ba-token", "\u200ba-token"},
		{"a token that is not ASCII", "Bearer 代幣", "代幣"},
		{"bytes that are not UTF-8", "Bearer \xff\xfe", "\xff\xfe"},
		{"a second scheme belongs to the token", "Bearer Bearer a-token", "Bearer a-token"},
		{"no header", "", ""},
		{"only white space", "   ", ""},
		{"the scheme alone", "Bearer", ""},
		{"the scheme and white space", "Bearer  \t\u3000", ""},
		{"white space before the scheme", " Bearer a-token", ""},
		{"a tab after the scheme", "Bearer\ta-token", ""},
		{"Unicode white space after the scheme", "Bearer\u00a0a-token", ""},
		{"a colon after the scheme", "Bearer: a-token", ""},
		{"no scheme", "a-token", ""},
		{"another scheme", "Basic YWJjOmRlZg==", ""},
		{"a longer scheme", "Bearers a-token", ""},
		{"wide letters are another scheme", "\uff22earer a-token", ""},
		{"a look-alike letter is another scheme", "\u0412earer a-token", ""},
		{"a letter with an accent is another scheme", "Be\u0301arer a-token", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expectedToken, AccessToken(tt.authorization))
		})
	}
}
