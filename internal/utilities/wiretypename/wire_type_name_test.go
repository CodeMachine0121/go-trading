package wiretypename

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type orderRequest struct {
	Item       itemRequest            `json:"item"`
	Items      []itemRequest          `json:"items"`
	Optional   *itemRequest           `json:"optional"`
	ByName     map[string]itemRequest `json:"byName"`
	Prices     pricesVo               `json:"prices"`
	PriceLists []pricesVo             `json:"priceLists"`
	Count      int                    `json:"count"`
	At         time.Time              `json:"at"`
}

type itemRequest struct {
	Name string `json:"name"`
}

type pricesVo []int

func TestKeepShowsATypeOfOursInThePackageItStoodIn(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		expected string
	}{
		{"the whole body", `[]`, "json: cannot unmarshal array into Go value of type models.orderRequest"},
		{"a field", `{"item":1}`, "json: cannot unmarshal number into Go struct field orderRequest.item of type models.itemRequest"},
		{"a list", `{"items":1}`, "json: cannot unmarshal number into Go struct field orderRequest.items of type []models.itemRequest"},
		{"an element", `{"items":[1]}`, "json: cannot unmarshal number into orderRequest.items.0 of type models.itemRequest"},
		{"a map", `{"byName":1}`, "json: cannot unmarshal number into Go struct field orderRequest.byName of type map[string]models.itemRequest"},
		{"a key that spells the type", `{"byName":{" of type wiretypename.itemRequest":1}}`,
			"json: cannot unmarshal number into Go struct field orderRequest.byName. of type wiretypename.itemRequest of type models.itemRequest"},
		{"a value object", `{"prices":1}`, "json: cannot unmarshal number into Go struct field orderRequest.prices of type vo.pricesVo"},
		{"a list of value objects", `{"priceLists":1}`,
			"json: cannot unmarshal number into Go struct field orderRequest.priceLists of type []vo.pricesVo"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decodeError := json.Unmarshal([]byte(tt.body), &orderRequest{})
			require.Error(t, decodeError)

			kept := Keep(decodeError, Models)

			require.EqualError(t, kept, tt.expected)
			require.ErrorIs(t, kept, decodeError)
			_, isTypeError := errors.AsType[*json.UnmarshalTypeError](kept)
			assert.True(t, isTypeError)
		})
	}
}

func TestKeepLeavesAPointerInFrontOfTheType(t *testing.T) {
	kept := Keep(&json.UnmarshalTypeError{Value: "number", Type: reflect.TypeFor[*itemRequest]()}, AssistantQueries)

	assert.EqualError(t, kept, "json: cannot unmarshal number into Go value of type *assistantqueries.itemRequest")
}

func TestKeepLeavesTheWordsAroundTheErrorAlone(t *testing.T) {
	refused := errors.New("refused")

	kept := Keep(fmt.Errorf("%w: read answer: %w", refused, json.Unmarshal([]byte(`1`), &itemRequest{})), MarketData)

	require.EqualError(t, kept, "refused: read answer: json: cannot unmarshal number into Go value of type marketdata.itemRequest")
	assert.ErrorIs(t, kept, refused)
}

func TestKeepReturnsAnErrorThatNamesNoTypeOfOurs(t *testing.T) {
	for name, err := range map[string]error{
		"no error":            nil,
		"a plain error":       errors.New("of type wiretypename.itemRequest"),
		"a syntax error":      json.Unmarshal([]byte(`{`), &orderRequest{}),
		"a type of Go":        json.Unmarshal([]byte(`{"count":"a"}`), &orderRequest{}),
		"a type of a library": json.Unmarshal([]byte(`{"at":"a"}`), &orderRequest{}),
		"no type at all":      &json.UnmarshalTypeError{Value: "number"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, err, Keep(err, Models))
		})
	}
}

func TestKeepInScriptShowsOnlyTheGivenTypesInVo(t *testing.T) {
	scriptTypes := []reflect.Type{reflect.TypeFor[pricesVo](), reflect.TypeFor[itemRequest]()}
	tests := []struct {
		name     string
		text     string
		expected string
	}{
		{"one", "cannot use type wiretypename.pricesVo as type float64", "cannot use type vo.pricesVo as type float64"},
		{"two in one text", "wiretypename.pricesVo and *wiretypename.itemRequest", "vo.pricesVo and *vo.itemRequest"},
		{"twice", "[]wiretypename.pricesVo, wiretypename.pricesVo", "[]vo.pricesVo, vo.pricesVo"},
		{"the script's own", "main.pricesVo", "main.pricesVo"},
		{"a longer name", "wiretypename.pricesVoList", "wiretypename.pricesVoList"},
		{"a longer package", "mywiretypename.pricesVo a.wiretypename.pricesVo", "mywiretypename.pricesVo a.wiretypename.pricesVo"},
		{"a type that was not given", "wiretypename.orderRequest", "wiretypename.orderRequest"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, KeepInScript(tt.text, scriptTypes...))
		})
	}
}
