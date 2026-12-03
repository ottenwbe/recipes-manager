// SPDX-License-Identifier: MIT

package sources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"golang.org/x/oauth2"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Token encryption", func() {
	const testEncryptionKey = "test-secret-key-12345"

	Context("encryptToken/decryptToken", func() {
		BeforeEach(func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, testEncryptionKey)
		})

		AfterEach(func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, "")
		})

		It("should encrypt and decrypt a token", func() {
			token := &oauth2.Token{
				AccessToken:  "test-access-token",
				TokenType:    "Bearer",
				RefreshToken: "test-refresh-token",
				Expiry:       time.Time{},
			}

			encrypted, err := encryptToken(token)
			Expect(err).ToNot(HaveOccurred())
			// The encrypted payload must not contain the raw token material
			Expect(string(encrypted)).NotTo(Equal("test-access-token"))

			decrypted, err := decryptToken(encrypted)
			Expect(err).ToNot(HaveOccurred())
			Expect(decrypted.AccessToken).To(Equal(token.AccessToken))
			Expect(decrypted.RefreshToken).To(Equal(token.RefreshToken))
		})

		It("should refuse encryption and decryption when no key is configured", func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, "")

			token := &oauth2.Token{
				AccessToken: "plaintext-token",
			}

			_, err := encryptToken(token)
			Expect(err).To(MatchError(errNoEncryptionKey))
			_, err = decryptToken([]byte(`{"access_token":"plaintext-token"}`))
			Expect(err).To(MatchError(errNoEncryptionKey))
			Expect(ValidateTokenEncryptionKey()).To(MatchError(errNoEncryptionKey))
		})
	})

	Context("save and read encrypted token file", func() {
		BeforeEach(func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, testEncryptionKey)
		})

		AfterEach(func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, "")
		})

		It("should save and read an encrypted token file", func() {
			tmpDir, mkdirErr := os.MkdirTemp("", "token-store-test")
			Expect(mkdirErr).ToNot(HaveOccurred())
			tokenFile := filepath.Join(tmpDir, "test-token.json")

			token := &oauth2.Token{
				AccessToken:  "file-test-token",
				RefreshToken: "file-test-refresh",
			}

			err := saveEncryptedTokenFile(tokenFile, token)
			Expect(err).ToNot(HaveOccurred())

			// The file must not contain plaintext token material
			content, err := os.ReadFile(tokenFile)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(content)).NotTo(ContainSubstring("file-test-token"))

			readToken, err := readTokenFile(tokenFile)
			Expect(err).ToNot(HaveOccurred())
			Expect(readToken.AccessToken).To(Equal(token.AccessToken))
			Expect(readToken.RefreshToken).To(Equal(token.RefreshToken))

			err = os.Remove(tokenFile)
			Expect(err).ToNot(HaveOccurred())
		})

		It("should migrate a legacy plaintext token file to encrypted storage", func() {
			tmpDir, mkdirErr := os.MkdirTemp("", "token-store-legacy-test")
			Expect(mkdirErr).ToNot(HaveOccurred())
			tokenFile := filepath.Join(tmpDir, "legacy-token.json")
			legacyToken := &oauth2.Token{AccessToken: "legacy-access", RefreshToken: "legacy-refresh"}
			legacyData, marshalErr := json.Marshal(legacyToken)
			Expect(marshalErr).ToNot(HaveOccurred())
			Expect(os.WriteFile(tokenFile, legacyData, 0644)).To(Succeed())

			readToken, err := readTokenFile(tokenFile)
			Expect(err).ToNot(HaveOccurred())
			Expect(readToken.AccessToken).To(Equal(legacyToken.AccessToken))
			Expect(readToken.RefreshToken).To(Equal(legacyToken.RefreshToken))

			storedData, err := os.ReadFile(tokenFile)
			Expect(err).ToNot(HaveOccurred())
			Expect(string(storedData)).ToNot(ContainSubstring(legacyToken.AccessToken))
			Expect(decryptToken(storedData)).Error().Should(Succeed())
			fileInfo, err := os.Stat(tokenFile)
			Expect(err).ToNot(HaveOccurred())
			Expect(fileInfo.Mode().Perm()).To(Equal(os.FileMode(0600)))
		})
	})

	Context("encryptionKey", func() {
		It("should return nil when no key is configured", func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, "")
			Expect(encryptionKey()).To(BeNil())
		})

		It("should return a 32-byte key when configured", func() {
			config.Config.SetDefault(TokenEncryptionKeyCfg, "test-password")
			key := encryptionKey()
			Expect(key).NotTo(BeNil())
			Expect(len(key)).To(Equal(32))
			Expect(ValidateTokenEncryptionKey()).To(Succeed())
		})
	})
})
