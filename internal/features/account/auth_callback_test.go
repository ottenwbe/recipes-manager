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

	claimsWithEmail := func(email string) map[string]interface{} {
		return map[string]interface{}{"email": email}
	}

	Context("OnAuthenticatedCallback", func() {
		It("rejects claims without an email", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, map[string]interface{}{})

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("email claim missing in id token"))
		})

		It("rejects unknown accounts", func() {
			callback := account.OnAuthenticatedCallback(repo)

			err := callback(ctx, claimsWithEmail("unknown@example.com"))

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(Equal("account not found"))
		})

		It("stores the account in the context for known accounts", func() {
			acc, err := repo.NewAccount("known@example.com", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedCallback(repo)
			err = callback(ctx, claimsWithEmail("known@example.com"))

			Expect(err).ToNot(HaveOccurred())
			stored, ok := ctx.Get(account.AccountContextKey)
			Expect(ok).To(BeTrue())
			Expect(stored).To(Equal(acc))
		})
	})

	Context("OnAuthenticatedWithTypeCallback", func() {
		It("accepts accounts with the expected type", func() {
			_, err := repo.NewAccount("known@example.com", models.KEYCLOAK)
			Expect(err).ToNot(HaveOccurred())

			callback := account.OnAuthenticatedWithTypeCallback(repo, models.KEYCLOAK)
			err = callback(ctx, claimsWithEmail("known@example.com"))

			Expect(err).ToNot(HaveOccurred())
		})

		It("rejects accounts with a different type", func() {
			_, err := repo.NewAccount("known@example.com", models.KEYCLOAK)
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
