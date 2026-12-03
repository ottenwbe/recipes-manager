// SPDX-License-Identifier: MIT

package sources

import (
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("AccountSourceMiddleware", func() {
	var (
		mockService *MockAccountSourceService
		acc         *models.Account
		otherAcc    = models.AccID(uuid.New())
		srcID       = uuid.New().String()
		engine      *gin.Engine
	)

	ownSource := &models.AccountSource{
		ID:        models.AccID(uuid.New()),
		AccountID: models.AccID(uuid.New()),
		SourceID:  srcID,
		Type:      models.GoogleDriveSource,
	}

	BeforeEach(func() {
		gin.SetMode(gin.TestMode)
		acc = &models.Account{ID: ownSource.AccountID}
		mockService = NewMockAccountSourceService()
		mockService.GetAccountSourceFunc = func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
			if accountID == ownSource.AccountID && sourceID == srcID {
				return ownSource, nil
			}
			return nil, nil
		}

		handlerCalled := false
		engine = gin.New()
		engine.GET("/api/v1/accounts/me/sources/:sourceId", func(c *gin.Context) {
			if acc != nil {
				c.Set(account.AccountContextKey, acc)
			}
		}, chainMiddleware(AccountSourceMiddleware(mockService), func(c *server.APICallContext) {
			handlerCalled = true
			c.JSON(http.StatusOK, server.H{"ok": true})
		}))
		_ = handlerCalled
	})

	doReq := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/me/sources/"+srcID, nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	It("returns 401 when no account is authenticated", func() {
		acc = nil
		rec := doReq()
		Expect(rec.Code).To(Equal(http.StatusUnauthorized))
	})

	It("returns 403 when the source belongs to another account (IDOR)", func() {
		acc = &models.Account{ID: otherAcc}
		rec := doReq()
		Expect(rec.Code).To(Equal(http.StatusForbidden))
	})

	It("passes when the account owns the source", func() {
		rec := doReq()
		Expect(rec.Code).To(Equal(http.StatusOK))
	})
})
