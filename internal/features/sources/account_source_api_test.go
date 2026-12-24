// SPDX-License-Identifier: MIT

package sources

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/features/recipes"
	"github.com/ottenwbe/recipes-manager/internal/server"
	"github.com/ottenwbe/recipes-manager/models"
	"golang.org/x/oauth2"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Account Source API", func() {
	var (
		mockService     *MockAccountSourceService
		mockSyncService *MockSyncService
		mockRecipes     recipes.RecipeStore
		acc             *models.Account
		newAPIHandler   func(middleware ...gin.HandlerFunc) http.Handler
	)

	BeforeEach(func() {
		mockService = NewMockAccountSourceService()
		mockSyncService = NewMockSyncService()
		mockRecipes = nil // Can be mocked if needed
		acc = &models.Account{ID: models.AccID(uuid.New())}

		newAPIHandler = func(middleware ...gin.HandlerFunc) http.Handler {
			handler := server.NewHandler("*", middleware...)
			api := &AccountSourceAPI{
				accountSourceService: mockService,
				syncService:          mockSyncService,
				recipes:              mockRecipes,
			}
			api.PrepareAPI(handler)
			return handler
		}
	})

	Describe("GET /api/v1/accounts/me/sources", func() {
		It("should return 401 when not authenticated", func() {
			rec := doRequest(newAPIHandler(), http.MethodGet, "/api/v1/accounts/me/sources", nil)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("should return account sources when authenticated", func() {
			mockService.GetAccountSourcesFunc = func(accountID models.AccID) ([]*models.AccountSource, error) {
				return []*models.AccountSource{
					{SourceID: uuid.New().String(), Type: models.GoogleDriveSource, Name: "My Drive"},
				}, nil
			}

			rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodGet, "/api/v1/accounts/me/sources", nil)
			Expect(rec.Code).To(Equal(http.StatusOK))

			var response []*models.AccountSource
			err := json.NewDecoder(rec.Body).Decode(&response)
			Expect(err).ToNot(HaveOccurred())
			Expect(response).To(HaveLen(1))
			Expect(response[0].Name).To(Equal("My Drive"))
		})
	})

	Describe("POST /api/v1/accounts/me/sources", func() {
		It("should return 401 when not authenticated", func() {
			body, _ := json.Marshal(ConnectAccountSourceRequest{
				Type: models.GoogleDriveSource,
				Name: "My Drive",
			})
			rec := doRequest(newAPIHandler(), http.MethodPost, "/api/v1/accounts/me/sources", body)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("should return 400 for invalid request body", func() {
			rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodPost, "/api/v1/accounts/me/sources", []byte("{invalid"))
			Expect(rec.Code).To(Equal(http.StatusBadRequest))
		})

		It("should create a new account source", func() {
			expectedSource := &models.AccountSource{
				ID:        models.AccID(uuid.New()),
				AccountID: acc.ID,
				SourceID:  uuid.New().String(),
				Type:      models.GoogleDriveSource,
				Name:      "My New Drive",
			}
			mockService.CreateAccountSourceFunc = func(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error) {
				return expectedSource, nil
			}
			mockService.StartOAuthFlowFunc = func(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
				return "http://oauth.url", nil
			}

			body, _ := json.Marshal(ConnectAccountSourceRequest{
				SourceID: "google-drive",
				Type:     models.GoogleDriveSource,
				Name:     "My New Drive",
			})
			rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodPost, "/api/v1/accounts/me/sources", body)
			Expect(rec.Code).To(Equal(http.StatusCreated))

			var response AccountSourceResponse
			err := json.NewDecoder(rec.Body).Decode(&response)
			Expect(err).ToNot(HaveOccurred())
			Expect(response.AccountSource.Name).To(Equal("My New Drive"))
			Expect(response.OAuthURL).To(Equal("http://oauth.url"))
		})
	})

	Describe("GET /api/v1/accounts/me/sources/:sourceId", func() {
		It("should return 401 when not authenticated", func() {
			rec := doRequest(newAPIHandler(), http.MethodGet, "/api/v1/accounts/me/sources/123", nil)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("should return 403 when the source is unknown to the account (IDOR guard)", func() {
			mockService.GetAccountSourceFunc = func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
				return nil, nil
			}

			rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodGet, "/api/v1/accounts/me/sources/nonexistent", nil)
			Expect(rec.Code).To(Equal(http.StatusForbidden))
		})
	})

	Describe("DELETE /api/v1/accounts/me/sources/:sourceId", func() {
		It("should return 401 when not authenticated", func() {
			rec := doRequest(newAPIHandler(), http.MethodDelete, "/api/v1/accounts/me/sources/123", nil)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized))
		})

		It("should delete the account source", func() {
			mockService.GetAccountSourceFunc = func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
				return &models.AccountSource{SourceID: sourceID, AccountID: accountID}, nil
			}
			mockService.DeleteAccountSourceFunc = func(accountID models.AccID, sourceID string) error {
				return nil
			}

			rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodDelete, "/api/v1/accounts/me/sources/123", nil)
			Expect(rec.Code).To(Equal(http.StatusNoContent))
		})
	})
})

// withAccount returns a gin middleware that injects the given account into
// the request context (as done by the real authentication middleware).
func withAccount(acc *models.Account) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(account.AccountContextKey, acc)
		c.Next()
	}
}

// doRequest executes the given handler against the given request and returns
// the response recorder.
func doRequest(handler http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

var _ = Describe("Account Source API rate limiting", func() {
	var (
		mockService     *MockAccountSourceService
		mockSyncService *MockSyncService
		acc             *models.Account
		newAPIHandler   func(middleware ...gin.HandlerFunc) http.Handler
	)

	BeforeEach(func() {
		mockService = NewMockAccountSourceService()
		mockSyncService = NewMockSyncService()
		acc = &models.Account{ID: models.AccID(uuid.New())}

		newAPIHandler = func(middleware ...gin.HandlerFunc) http.Handler {
			handler := server.NewHandler("*", middleware...)
			api := &AccountSourceAPI{
				accountSourceService: mockService,
				syncService:          mockSyncService,
			}
			api.PrepareAPI(handler)
			return handler
		}
	})

	It("POST /sync returns 429 with Retry-After when the rate limiter blocks", func() {
		// The ownership guard must pass for the request to reach the handler
		mockService.GetAccountSourceFunc = func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
			return &models.AccountSource{SourceID: sourceID, AccountID: accountID}, nil
		}
		mockSyncService.CheckRateLimitFunc = func(accountID models.AccID, sourceID string) error {
			return &RateLimitError{RetryAfter: 90 * time.Second}
		}

		rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodPost, "/api/v1/accounts/me/sources/"+uuid.New().String()+"/sync", nil)
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Header().Get("Retry-After")).To(Equal("90"))
	})

	It("PATCH /recipes returns 429 with Retry-After when the sync is rate limited", func() {
		mockService.GetAccountSourceFunc = func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
			return &models.AccountSource{SourceID: sourceID, AccountID: accountID}, nil
		}
		mockSyncService.SyncWithCountFunc = func(accountID models.AccID, sourceID string) (int, error) {
			return 0, &RateLimitError{RetryAfter: 30 * time.Second}
		}

		rec := doRequest(newAPIHandler(withAccount(acc)), http.MethodPatch, "/api/v1/accounts/me/sources/"+uuid.New().String()+"/recipes", []byte("{}"))
		Expect(rec.Code).To(Equal(http.StatusTooManyRequests))
		Expect(rec.Header().Get("Retry-After")).To(Equal("30"))
	})
})

// Mock types for testing
type MockAccountSourceService struct {
	GetAccountSourcesFunc       func(accountID models.AccID) ([]*models.AccountSource, error)
	GetAccountSourceFunc        func(accountID models.AccID, sourceID string) (*models.AccountSource, error)
	CreateAccountSourceFunc     func(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error)
	UpdateAccountSourceFunc     func(accountID models.AccID, sourceID string, updates map[string]interface{}) (*models.AccountSource, error)
	DeleteAccountSourceFunc     func(accountID models.AccID, sourceID string) error
	StartOAuthFlowFunc          func(accountID models.AccID, sourceID string, redirectURL string) (string, error)
	CompleteOAuthFlowFunc       func(accountID models.AccID, sourceID string, code string) error
	GetSyncStatusFunc           func(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error)
	TriggerSyncFunc             func(accountID models.AccID, sourceID string) error
	EnsureSourceClientFunc      func(accountID models.AccID, sourceID string) error
	ExportRecipesFunc           func(accountID models.AccID, sourceID string, recipes []*models.Recipe) (int, error)
	DeleteAllAccountSourcesFunc func(accountID models.AccID) error
}

func NewMockAccountSourceService() *MockAccountSourceService {
	return &MockAccountSourceService{
		GetAccountSourcesFunc: func(accountID models.AccID) ([]*models.AccountSource, error) {
			return nil, nil
		},
		GetAccountSourceFunc: func(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
			return nil, nil
		},
		CreateAccountSourceFunc: func(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error) {
			return nil, nil
		},
		UpdateAccountSourceFunc: func(accountID models.AccID, sourceID string, updates map[string]interface{}) (*models.AccountSource, error) {
			return nil, nil
		},
		DeleteAccountSourceFunc: func(accountID models.AccID, sourceID string) error {
			return nil
		},
		StartOAuthFlowFunc: func(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
			return "", nil
		},
		CompleteOAuthFlowFunc: func(accountID models.AccID, sourceID string, code string) error {
			return nil
		},
		GetSyncStatusFunc: func(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error) {
			return models.SyncStatusUnknown, nil
		},
		TriggerSyncFunc: func(accountID models.AccID, sourceID string) error {
			return nil
		},
		EnsureSourceClientFunc: func(accountID models.AccID, sourceID string) error {
			return nil
		},
		ExportRecipesFunc: func(accountID models.AccID, sourceID string, recipes []*models.Recipe) (int, error) {
			return len(recipes), nil
		},
		DeleteAllAccountSourcesFunc: func(accountID models.AccID) error {
			return nil
		},
	}
}

func (m *MockAccountSourceService) GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error) {
	return m.GetAccountSourcesFunc(accountID)
}

func (m *MockAccountSourceService) GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
	return m.GetAccountSourceFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) CreateAccountSource(accountID models.AccID, sourceType models.SourceType, name string) (*models.AccountSource, error) {
	return m.CreateAccountSourceFunc(accountID, sourceType, name)
}

func (m *MockAccountSourceService) UpdateAccountSource(accountID models.AccID, sourceID string, updates map[string]interface{}) (*models.AccountSource, error) {
	return m.UpdateAccountSourceFunc(accountID, sourceID, updates)
}

func (m *MockAccountSourceService) DeleteAccountSource(accountID models.AccID, sourceID string) error {
	return m.DeleteAccountSourceFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) StartOAuthFlow(accountID models.AccID, sourceID string, redirectURL string) (string, error) {
	return m.StartOAuthFlowFunc(accountID, sourceID, redirectURL)
}

func (m *MockAccountSourceService) CompleteOAuthFlow(accountID models.AccID, sourceID string, code string) error {
	return m.CompleteOAuthFlowFunc(accountID, sourceID, code)
}

func (m *MockAccountSourceService) GetSyncStatus(accountID models.AccID, sourceID string) (models.SourceSyncStatus, error) {
	return m.GetSyncStatusFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) TriggerSync(accountID models.AccID, sourceID string) error {
	return m.TriggerSyncFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) EnsureSourceClient(accountID models.AccID, sourceID string) error {
	return m.EnsureSourceClientFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) ExportRecipes(accountID models.AccID, sourceID string, recipes []*models.Recipe) (int, error) {
	return m.ExportRecipesFunc(accountID, sourceID, recipes)
}

func (m *MockAccountSourceService) DeleteAllAccountSources(accountID models.AccID) error {
	return m.DeleteAllAccountSourcesFunc(accountID)
}

type MockSyncService struct {
	SyncAccountSourceFunc func(accountID models.AccID, sourceID string) error
	SyncWithCountFunc     func(accountID models.AccID, sourceID string) (int, error)
	CheckRateLimitFunc    func(accountID models.AccID, sourceID string) error
}

func NewMockSyncService() *MockSyncService {
	return &MockSyncService{
		SyncAccountSourceFunc: func(accountID models.AccID, sourceID string) error {
			return nil
		},
		SyncWithCountFunc: func(accountID models.AccID, sourceID string) (int, error) {
			return 0, nil
		},
		CheckRateLimitFunc: func(accountID models.AccID, sourceID string) error {
			return nil
		},
	}
}

func (m *MockSyncService) SyncAccountSource(ctx context.Context, accountID models.AccID, sourceID string) error {
	return m.SyncAccountSourceFunc(accountID, sourceID)
}

func (m *MockSyncService) SyncWithCount(ctx context.Context, accountID models.AccID, sourceID string) (int, error) {
	return m.SyncWithCountFunc(accountID, sourceID)
}

func (m *MockSyncService) CheckRateLimit(accountID models.AccID, sourceID string) error {
	return m.CheckRateLimitFunc(accountID, sourceID)
}

func (m *MockAccountSourceService) OAuthLoginConfigForAccount() (*oauth2.Config, error) {
	return nil, nil
}
