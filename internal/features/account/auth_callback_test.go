// SPDX-License-Identifier: MIT

package account_test

import (
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/models"
)

var _ = Describe("Auth callbacks", func() {

	var (
		repo *account.MockAccountRepository
		ctx  *gin.Context
	)

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		repo = account.NewMockAccountRepository()
		ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	})

	claimsWithIdentity := func(email, issuer, subject string) map[string]interface{} {
		return map[string]interface{}{
			"email":          email,
			"email_verified": true,
			"iss":            issuer,
			"sub":            subject,
		}
	}
	claimsWithEmail := func(email string) map[string]interface{} {
		return claimsWithIdentity(email, "https://identity.example/realm/recipes", "subject-123")
	}

	Context("OnAuthenticatedCallback", func() {
		It("rejects claims without an email", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, map[string]interface{}{})

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("email claim missing in id token"))
		})

		It("rejects claims without a verified email", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, map[string]interface{}{"email": "known@example.com"})

			Expect(err).To(MatchError("email claim is not verified"))
		})

		It("rejects claims without an OIDC issuer", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, map[string]interface{}{
				"email":          "known@example.com",
				"email_verified": true,
				"sub":            "subject-123",
			})

			Expect(err).To(MatchError("OIDC issuer claim missing in id token"))
		})

		It("rejects an explicitly unverified email", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, map[string]interface{}{
				"email":          "known@example.com",
				"email_verified": false,
			})

			Expect(err).To(MatchError("email claim is not verified"))
		})

		It("rejects unknown accounts", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, claimsWithEmail("unknown@example.com"))

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("account not found"))
		})

		It("stores the account in the context for known accounts", func() {
			acc, err := repo.NewAccountWithIdentity("known@example.com", "https://identity.example/realm/recipes", "subject-123", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedCallback(repo)
			err = callback(ctx, claimsWithEmail("known@example.com"))

			Expect(err).ToNot(HaveOccurred())
			stored, ok := ctx.Get(account.AccountContextKey)
			Expect(ok).To(BeTrue())
			Expect(stored).To(Equal(acc))
		})

		It("resolves accounts by issuer and subject even when email is shared", func() {
			_, err := repo.NewAccountWithIdentity("shared@example.com", "https://idp-one.example/realm", "subject-one", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())
			accountTwo, err := repo.NewAccountWithIdentity("shared@example.com", "https://idp-two.example/realm", "subject-two", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedCallback(repo)
			err = callback(ctx, claimsWithIdentity("shared@example.com", "https://idp-two.example/realm", "subject-two"))

			Expect(err).ToNot(HaveOccurred())
			stored, ok := ctx.Get(account.AccountContextKey)
			Expect(ok).To(BeTrue())
			Expect(stored).To(Equal(accountTwo))
		})
	})

	Context("OnAuthenticatedWithTypeCallback", func() {
		It("accepts accounts with the expected type", func() {
			_, err := repo.NewAccountWithIdentity("known@example.com", "https://identity.example/realm/recipes", "subject-123", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedWithTypeCallback(repo, models.KEYCLOAK)
			err = callback(ctx, claimsWithEmail("known@example.com"))

			Expect(err).ToNot(HaveOccurred())
		})

		It("rejects accounts with a different type", func() {
			_, err := repo.NewAccountWithIdentity("known@example.com", "https://identity.example/realm/recipes", "subject-123", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedWithTypeCallback(repo, models.Type(42))
			err = callback(ctx, claimsWithEmail("known@example.com"))

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("account type not authorized"))
		})

		It("rejects unknown accounts", func() {
			callback := account.OnAuthenticatedWithTypeCallback(repo, models.KEYCLOAK)

			err := callback(ctx, claimsWithEmail("unknown@example.com"))

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("account not found"))
		})
	})
})
