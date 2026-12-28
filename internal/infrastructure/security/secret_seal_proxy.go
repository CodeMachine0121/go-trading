package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// secretSealKeyLength is the required decoded key length in bytes (AES-256), enforced so a short key fails at startup.
const secretSealKeyLength = 32

// SecretSealProxy uses AES-GCM so tampered ciphertext fails instead of decrypting to different bytes, with a fresh
// nonce per seal so equal secrets look unrelated.
type SecretSealProxy struct {
	// aeadCipher is nil when no usable key was configured.
	aeadCipher cipher.AEAD
}

// NewSecretSealProxy tolerates a missing or invalid key so unrelated features still start; both methods then refuse.
func NewSecretSealProxy(base64Key string) *SecretSealProxy {
	key, err := base64.StdEncoding.DecodeString(base64Key)
	if err != nil || len(key) != secretSealKeyLength {
		return &SecretSealProxy{}
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return &SecretSealProxy{}
	}

	aeadCipher, err := cipher.NewGCM(block)
	if err != nil {
		return &SecretSealProxy{}
	}

	return &SecretSealProxy{aeadCipher: aeadCipher}
}

// Seal returns the nonce followed by the ciphertext as one encoded string, so the two cannot be stored apart.
func (p *SecretSealProxy) Seal(plaintext string) (string, error) {
	if p.aeadCipher == nil {
		return "", domainerror.ErrSecretSealUnavailable
	}

	nonce := make([]byte, p.aeadCipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal secret: %w", err)
	}

	sealed := p.aeadCipher.Seal(nonce, nonce, []byte(plaintext), nil)

	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Unseal fails, rather than returning an empty string, on anything that does not open.
func (p *SecretSealProxy) Unseal(sealed string) (string, error) {
	if p.aeadCipher == nil {
		return "", domainerror.ErrSecretSealUnavailable
	}

	sealedBytes, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", fmt.Errorf("unseal secret: %w", err)
	}

	nonceSize := p.aeadCipher.NonceSize()
	if len(sealedBytes) < nonceSize {
		return "", fmt.Errorf("unseal secret: 保存的內容比它的隨機料還短")
	}

	plaintext, err := p.aeadCipher.Open(
		nil, sealedBytes[:nonceSize], sealedBytes[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("unseal secret: %w", err)
	}

	return string(plaintext), nil
}
