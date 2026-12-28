package security

import (
	"crypto/rand"

	"github.com/CodeMachine0121/go-trading/internal/user"
)

// OpaqueIdentifierProxy mints 256 random bits and digests them like refresh tokens, since there is nothing to brute-force.
type OpaqueIdentifierProxy struct{}

func NewOpaqueIdentifierProxy() *OpaqueIdentifierProxy {
	return &OpaqueIdentifierProxy{}
}

// Mint's error is for future implementations; rand.Text never fails.
func (opaqueIdentifierProxy *OpaqueIdentifierProxy) Mint() (user.OpaqueIdentifierVo, error) {
	value := rand.Text()

	return user.OpaqueIdentifierVo{Value: value, Digest: digestOf(value)}, nil
}

func (opaqueIdentifierProxy *OpaqueIdentifierProxy) DigestOf(identifier string) string {
	return digestOf(identifier)
}
