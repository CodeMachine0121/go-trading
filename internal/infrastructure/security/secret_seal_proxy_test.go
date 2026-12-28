package security

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// aSealKey is thirty-two bytes as base64, the only usable key shape.
var aSealKey = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))

func TestSecretSealProxy_GivesBackWhatItWasGiven(t *testing.T) {
	secretSealProxy := NewSecretSealProxy(aSealKey)

	sealed, err := secretSealProxy.Seal("123456:AAHqwertyuiop1234")
	require.NoError(t, err)

	opened, err := secretSealProxy.Unseal(sealed)

	require.NoError(t, err)
	assert.Equal(t, "123456:AAHqwertyuiop1234", opened)
}

// A bot token must be recoverable, so it is encrypted rather than hashed.
func TestSecretSealProxy_StoresSomethingThatIsNotTheSecret(t *testing.T) {
	secretSealProxy := NewSecretSealProxy(aSealKey)

	sealed, err := secretSealProxy.Seal("123456:AAHqwertyuiop1234")

	require.NoError(t, err)
	assert.NotContains(t, sealed, "AAHqwertyuiop")
	assert.NotContains(t, sealed, "123456")
}

func TestSecretSealProxy_SealsTheSameSecretDifferentlyEveryTime(t *testing.T) {
	secretSealProxy := NewSecretSealProxy(aSealKey)

	first, firstError := secretSealProxy.Seal("the-same-token")
	require.NoError(t, firstError)
	second, secondError := secretSealProxy.Seal("the-same-token")
	require.NoError(t, secondError)

	assert.NotEqual(t, first, second)

	firstOpened, firstOpenError := secretSealProxy.Unseal(first)
	require.NoError(t, firstOpenError)
	secondOpened, secondOpenError := secretSealProxy.Unseal(second)
	require.NoError(t, secondOpenError)
	assert.Equal(t, firstOpened, secondOpened)
}

func TestSecretSealProxy_RefusesEverythingWhenItHasNoKey(t *testing.T) {
	testCases := []struct {
		name string
		key  string
	}{
		{name: "no key configured at all", key: ""},
		{name: "a key that is not base64", key: "not base64 at all!!"},
		{
			name: "a key of the wrong length",
			key:  base64.StdEncoding.EncodeToString([]byte("too short")),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			secretSealProxy := NewSecretSealProxy(testCase.key)

			sealed, err := secretSealProxy.Seal("123456:AAHqwertyuiop1234")
			require.ErrorIs(t, err, domainerror.ErrSecretSealUnavailable)
			assert.Empty(t, sealed, "拒絕保存的那一次不得吐出任何可以被存下去的東西")

			_, err = secretSealProxy.Unseal("anything")
			require.ErrorIs(t, err, domainerror.ErrSecretSealUnavailable)
		})
	}
}

func TestSecretSealProxy_RefusesStoredContentItCannotOpen(t *testing.T) {
	secretSealProxy := NewSecretSealProxy(aSealKey)
	sealed, err := secretSealProxy.Seal("123456:AAHqwertyuiop1234")
	require.NoError(t, err)

	otherKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("j", 32)))

	testCases := []struct {
		name   string
		proxy  *SecretSealProxy
		sealed string
	}{
		{name: "content that is not base64", proxy: secretSealProxy, sealed: "not base64!!"},
		{
			name:   "content shorter than its own random material",
			proxy:  secretSealProxy,
			sealed: base64.StdEncoding.EncodeToString([]byte("tiny")),
		},
		{
			name:   "content altered after it was stored",
			proxy:  secretSealProxy,
			sealed: sealed[:len(sealed)-6] + "AAAAAA",
		},
		{
			name:   "content sealed with a different key",
			proxy:  NewSecretSealProxy(otherKey),
			sealed: sealed,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			opened, unsealError := testCase.proxy.Unseal(testCase.sealed)

			require.Error(t, unsealError)
			assert.Empty(t, opened)
		})
	}
}
