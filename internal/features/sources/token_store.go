// SPDX-License-Identifier: MIT

package sources

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"golang.org/x/oauth2"
)

// TokenEncryptionKeyCfg is the config key for the passphrase used to encrypt
// per-account OAuth token files at rest (AES-256-GCM). Bound to env var
// RECIPES_MANAGER_DRIVE_TOKENENCRYPTIONKEY via the config's AutomaticEnv.
const TokenEncryptionKeyCfg = "drive.tokenEncryptionKey" // #nosec G101 -- this is a config key name, not a credential

func init() {
	config.Config.SetDefault(TokenEncryptionKeyCfg, "")
}

// errNoEncryptionKey is returned when an encrypted token file is read/written
// without a configured encryption key
var errNoEncryptionKey = errors.New("drive.tokenEncryptionKey is not configured")

// encryptionKey derives a 32-byte AES key from the configured secret.
// Returns nil if no key is configured.
func encryptionKey() []byte {
	passphrase := config.Config.GetString(TokenEncryptionKeyCfg)
	if passphrase == "" {
		return nil
	}
	key := sha256.Sum256([]byte(passphrase))
	return key[:]
}

// ValidateTokenEncryptionKey requires encryption to be configured before
// enabling account-specific token storage.
func ValidateTokenEncryptionKey() error {
	if encryptionKey() == nil {
		return errNoEncryptionKey
	}
	return nil
}

// encryptToken serializes and encrypts the token (AES-256-GCM).
func encryptToken(token *oauth2.Token) ([]byte, error) {
	plain, err := json.Marshal(token) // #nosec G117 -- the token is encrypted (AES-GCM) immediately below; never stored/logged in plaintext
	if err != nil {
		return nil, err
	}
	key := encryptionKey()
	if key == nil {
		return nil, errNoEncryptionKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	// nonce || ciphertext
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

// decryptToken reverses encryptToken. If no encryption key is configured, the
// data is treated as plaintext JSON (legacy/dev format).
func decryptToken(data []byte) (*oauth2.Token, error) {
	key := encryptionKey()
	if key == nil {
		return nil, errNoEncryptionKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, fmt.Errorf("encrypted token file too short")
	}
	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	tok := &oauth2.Token{}
	if err := json.Unmarshal(plain, tok); err != nil {
		return nil, err
	}
	return tok, nil
}

// saveEncryptedTokenFile writes the token to file, encrypted when a key is configured
func saveEncryptedTokenFile(file string, token *oauth2.Token) error {
	data, err := encryptToken(token)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		return err
	}
	return os.Chmod(file, 0600)
}

// readTokenFile reads and decrypts (if a key is configured) a token file
func readTokenFile(file string) (*oauth2.Token, error) {
	data, err := os.ReadFile(file) // #nosec G304 -- path is derived from the fixed source ID + account UUID
	if err != nil {
		return nil, err
	}
	token, err := decryptToken(data)
	if err == nil {
		return token, nil
	}
	if encryptionKey() == nil {
		return nil, errNoEncryptionKey
	}

	legacyToken := &oauth2.Token{}
	if json.Unmarshal(data, legacyToken) != nil || legacyToken.AccessToken == "" {
		return nil, err
	}
	if err := saveEncryptedTokenFile(file, legacyToken); err != nil {
		return nil, err
	}
	return legacyToken, nil
}
