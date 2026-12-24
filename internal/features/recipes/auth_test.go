// SPDX-License-Identifier: MIT

package recipes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
	"github.com/ottenwbe/recipes-manager/models"
)

func newTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	return c, rec
}

var _ = Describe("auth helpers", func() {
	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
	})

	AfterEach(func() {
		// restore the suite-wide defaults (see AGENTS.md: no leaked global state)
		config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
		config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)
	})

	Context("currentAccount", func() {
		It("fails when keycloak is disabled and unauthenticated writes are not allowed", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, false)

			c, _ := newTestContext()
			acc, err := currentAccount(c, config.Config)

			Expect(err).To(MatchError("authentication required"))
			Expect(acc).To(BeNil())
		})

		It("returns the nil-UUID placeholder in dev mode when unauthenticated writes are allowed", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, false)
			config.Config.SetDefault(auth.AllowUnauthenticatedWritesCfg, true)

			c, _ := newTestContext()
			acc, err := currentAccount(c, config.Config)

			Expect(err).ToNot(HaveOccurred())
			Expect(acc).ToNot(BeNil())
			Expect(acc.ID).To(Equal(models.AccID(uuid.Nil)))
		})

		It("fails when keycloak is enabled but no account is in the context", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)

			c, _ := newTestContext()
			acc, err := currentAccount(c, config.Config)

			Expect(err).To(MatchError("authentication required"))
			Expect(acc).To(BeNil())
		})

		It("fails when the context value has the wrong type", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)

			c, _ := newTestContext()
			c.Set(account.AccountContextKey, "not-an-account")
			acc, err := currentAccount(c, config.Config)

			Expect(err).To(MatchError("authentication required"))
			Expect(acc).To(BeNil())
		})

		It("returns the account from the context when keycloak is enabled", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)

			expected := models.NewAccount("alice@example.com", models.KEYCLOAK)
			c, _ := newTestContext()
			c.Set(account.AccountContextKey, expected)
			acc, err := currentAccount(c, config.Config)

			Expect(err).ToNot(HaveOccurred())
			Expect(acc).To(Equal(expected))
		})
	})

	Context("requireAccount", func() {
		It("writes 401 and returns false when authentication fails", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)

			c, rec := newTestContext()
			acc, ok := requireAccount(c, config.Config)

			Expect(ok).To(BeFalse())
			Expect(acc).To(BeNil())
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
			var body map[string]string
			Expect(json.Unmarshal(rec.Body.Bytes(), &body)).To(Succeed())
			Expect(body["error"]).To(Equal("authentication required"))
		})

		It("returns the account and true when authenticated", func() {
			config.Config.SetDefault(auth.KeycloakEnabledCfg, true)

			expected := models.NewAccount("bob@example.com", models.KEYCLOAK)
			c, rec := newTestContext()
			c.Set(account.AccountContextKey, expected)
			acc, ok := requireAccount(c, config.Config)

			Expect(ok).To(BeTrue())
			Expect(acc).To(Equal(expected))
			Expect(rec.Code).To(Equal(http.StatusOK)) // nothing written yet
		})
	})
})
