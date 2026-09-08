// Package secret encrypts the credentials shops hand us for their own
// databases. These are other people's production passwords: a dump of our
// database must not be a dump of theirs.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// ErrNotConfigured means no encryption key was supplied. Storing a shop's
// credentials is then refused outright rather than done in the clear.
var ErrNotConfigured = errors.New("encryption key is not configured")

// keyLen is 32 bytes: AES-256.
const keyLen = 32

type Box struct {
	aead cipher.AEAD
}

// NewBox reads the key from a base64 or raw 32-byte string. A missing key
// yields a Box that refuses to seal, which is caught at connection time with a
// clear message instead of silently writing plaintext.
func NewBox(key string) (*Box, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return &Box{}, nil
	}

	raw := []byte(key)
	if decoded, err := base64.StdEncoding.DecodeString(key); err == nil && len(decoded) == keyLen {
		raw = decoded
	}

	if len(raw) != keyLen {
		return nil, fmt.Errorf("encryption key must be %d bytes (raw or base64), got %d", keyLen, len(raw))
	}

	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("build cipher: %w", err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("build gcm: %w", err)
	}

	return &Box{aead: aead}, nil
}

func (b *Box) Configured() bool { return b != nil && b.aead != nil }

// Seal returns nonce||ciphertext. The nonce is stored alongside because it
// must be unique per message but need not be secret.
func (b *Box) Seal(plaintext string) ([]byte, error) {
	if !b.Configured() {
		return nil, ErrNotConfigured
	}
	if plaintext == "" {
		return nil, nil
	}

	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("read nonce: %w", err)
	}

	return b.aead.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

func (b *Box) Open(sealed []byte) (string, error) {
	if !b.Configured() {
		return "", ErrNotConfigured
	}
	if len(sealed) == 0 {
		return "", nil
	}

	size := b.aead.NonceSize()
	if len(sealed) < size {
		return "", errors.New("sealed value is too short")
	}

	plaintext, err := b.aead.Open(nil, sealed[:size], sealed[size:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}

// Mask renders a credential for display. The admin panel shows this and never
// the value itself; the only supported operation is replacing it.
func Mask(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	runes := []rune(value)
	if len(runes) <= 8 {
		return strings.Repeat("•", len(runes))
	}
	return string(runes[:4]) + strings.Repeat("•", 6) + string(runes[len(runes)-2:])
}
