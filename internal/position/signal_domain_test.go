package position

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSignalDomain_CarriesTheSignalItWasGiven(t *testing.T) {
	for _, signal := range []SignalVo{SignalBuy, SignalSell, SignalHold} {
		t.Run(string(signal), func(t *testing.T) {
			assert.Equal(t, signal, NewSignalDomain(signal).Value())
		})
	}
}

func TestSignalDomain_InWords(t *testing.T) {
	testCases := []struct {
		signal       SignalVo
		expectedWord string
	}{
		{signal: SignalBuy, expectedWord: "買入"},
		{signal: SignalSell, expectedWord: "賣出"},
		{signal: SignalHold, expectedWord: "持有"},
		// Unrecognised values are shown verbatim, not guessed.
		{signal: SignalVo("shrug"), expectedWord: "shrug"},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.signal), func(t *testing.T) {
			assert.Equal(t, testCase.expectedWord,
				NewSignalDomain(testCase.signal).InWords())
		})
	}
}

// Cash and no opinion are distinct targets; reading a sell as "leave it" would carry a position the signal asked to
// exit.
func TestSignalDomain_TargetPosition(t *testing.T) {
	testCases := []struct {
		signal         SignalVo
		expectedTarget TargetPositionVo
	}{
		{signal: SignalBuy, expectedTarget: TargetPositionLong},
		{signal: SignalSell, expectedTarget: TargetPositionFlat},
		{signal: SignalHold, expectedTarget: TargetPositionUnchanged},
		// Unrecognised signals leave the position unchanged rather than quietly closing it.
		{signal: SignalVo("shrug"), expectedTarget: TargetPositionUnchanged},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.signal), func(t *testing.T) {
			assert.Equal(t, testCase.expectedTarget,
				NewSignalDomain(testCase.signal).TargetPosition())
		})
	}
}

// Only sell is translated, because the reader is usually flat and can't act on 賣出.
func TestSignalDomain_HeadlineVerb(t *testing.T) {
	testCases := []struct {
		signal       SignalVo
		expectedVerb string
	}{
		{signal: SignalBuy, expectedVerb: "買入"},
		{signal: SignalSell, expectedVerb: "出場"},
		{signal: SignalHold, expectedVerb: "持有"},
		{signal: SignalVo("shrug"), expectedVerb: "shrug"},
	}

	for _, testCase := range testCases {
		t.Run(string(testCase.signal), func(t *testing.T) {
			assert.Equal(t, testCase.expectedVerb,
				NewSignalDomain(testCase.signal).HeadlineVerb())
		})
	}
}
