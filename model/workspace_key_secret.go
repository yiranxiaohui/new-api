package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var ErrWorkspaceKeyUnavailable = common.NewMessage("This workspace key cannot be retrieved. Create a new key.")

func workspaceKeyCipher() (cipher.AEAD, error) {
	// InitEnv makes CRYPTO_SECRET fall back to SESSION_SECRET. Both values must
	// remain persistent across restarts so existing workspace keys stay readable.
	secret := strings.TrimSpace(common.CryptoSecret)
	if secret == "" {
		return nil, errors.New("workspace key encryption is not configured")
	}
	key := sha256.Sum256([]byte("workspace-key-v1:" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encryptWorkspaceKeySecret(secret string) (string, error) {
	aead, err := workspaceKeyCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := aead.Seal(nonce, nonce, []byte(secret), []byte("workspace-key-v1"))
	return "v1:" + base64.RawStdEncoding.EncodeToString(ciphertext), nil
}

func decryptWorkspaceKeySecret(ciphertext string) (string, error) {
	aead, err := workspaceKeyCipher()
	if err != nil {
		return "", ErrWorkspaceKeyUnavailable
	}
	encoded, ok := strings.CutPrefix(ciphertext, "v1:")
	if !ok {
		return "", ErrWorkspaceKeyUnavailable
	}
	data, err := base64.RawStdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(data) < aead.NonceSize()+aead.Overhead() {
		return "", ErrWorkspaceKeyUnavailable
	}
	plaintext, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte("workspace-key-v1"))
	if err != nil || len(plaintext) == 0 {
		return "", ErrWorkspaceKeyUnavailable
	}
	return string(plaintext), nil
}
