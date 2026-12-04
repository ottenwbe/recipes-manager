// SPDX-License-Identifier: MIT

package auth

import (
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("OAuth State", func() {
	BeforeEach(func() {
		// Clear the state map before each test
		States = &StateMap{m: make(map[string]*State)}
	})

	Describe("State struct", func() {
		It("should report expiration correctly", func() {
			state := &State{
				StateString: "test",
				createdAt:   time.Now().Add(-11 * time.Minute),
			}
			Expect(state.expired()).To(BeTrue())

			state.createdAt = time.Now().Add(-9 * time.Minute)
			Expect(state.expired()).To(BeFalse())
		})

		It("should identify account-specific states", func() {
			state := &State{
				StateString: "test",
				AccountID:   models.AccID(uuid.New()),
			}
			Expect(state.IsAccountSpecific()).To(BeTrue())

			state.AccountID = models.AccID{}
			Expect(state.IsAccountSpecific()).To(BeFalse())
		})
	})

	Describe("StateMap", func() {
		It("should create and retrieve states", func() {
			state := States.CreateState("http://return.url", false)
			Expect(state).ToNot(BeNil())
			Expect(state.StateString).ToNot(BeEmpty())

			retrieved, ok := States.Get(state.StateString)
			Expect(ok).To(BeTrue())
			Expect(retrieved).To(Equal(state))
		})

		It("should return nil for non-existent states", func() {
			_, ok := States.Get("nonexistent")
			Expect(ok).To(BeFalse())
		})

		It("should delete states on FindAndDelete", func() {
			state := States.CreateState("http://return.url", false)
			retrieved := States.FindAndDelete(state.StateString)
			Expect(retrieved).To(Equal(state))

			_, ok := States.Get(state.StateString)
			Expect(ok).To(BeFalse())
		})

		It("should return nil for expired states on FindAndDelete", func() {
			state := &State{
				StateString: "expired",
				createdAt:   time.Now().Add(-11 * time.Minute),
			}
			States.m["expired"] = state

			retrieved := States.FindAndDelete("expired")
			Expect(retrieved).To(BeNil())
		})

		It("should purge expired states on retrieval", func() {
			state := &State{
				StateString: "expired",
				createdAt:   time.Now().Add(-11 * time.Minute),
			}
			States.m["expired"] = state

			_, ok := States.Get("expired")
			Expect(ok).To(BeFalse())
		})

		It("should create account-specific states with validated return URL", func() {
			accountID := models.AccID(uuid.New())
			sourceID := uuid.New().String()

			// Use a valid return URL
			state := States.CreateAccountSourceState(
				"http://localhost:8080/#!/src",
				false,
				accountID,
				sourceID,
				models.GoogleDriveSource,
			)
			Expect(state).ToNot(BeNil())
			Expect(state.AccountID).To(Equal(accountID))
			Expect(state.SourceID).To(Equal(sourceID))
			Expect(state.SourceType).To(Equal(models.GoogleDriveSource))
			Expect(state.IsAccountSpecific()).To(BeTrue())
		})

		It("should reject invalid return URLs for account-specific states", func() {
			accountID := models.AccID(uuid.New())
			sourceID := uuid.New().String()

			// Use an invalid return URL (not in allowlist)
			state := States.CreateAccountSourceState(
				"http://evil.com/steal",
				false,
				accountID,
				sourceID,
				models.GoogleDriveSource,
			)
			// Should return nil because the URL is not in the allowlist
			Expect(state).To(BeNil())
		})

		It("should cap the number of states", func() {
			// Create MaxStates + 1 states
			for i := 0; i < MaxStates+1; i++ {
				States.CreateState("http://return.url", false)
			}

			// The state map should not exceed MaxStates
			Expect(len(States.m)).To(BeNumerically("<=", MaxStates))
		})
	})

	Describe("OAuth state cookie", func() {
		It("binds the state cookie to the initiating browser", func() {
			state := "0123456789abcdef0123456789abcdef"
			writer := httptest.NewRecorder()
			Expect(SetOAuthStateCookie(writer, state)).To(BeTrue())

			cookies := writer.Result().Cookies()
			Expect(cookies).To(HaveLen(1))
			Expect(cookies[0].Name).To(Equal(OAuthStateCookiePrefix + state))
			Expect(cookies[0].Value).To(Equal(state))
			Expect(cookies[0].HttpOnly).To(BeTrue())
			Expect(cookies[0].Secure).To(BeTrue())
			Expect(cookies[0].SameSite).To(Equal(http.SameSiteLaxMode))

			request := httptest.NewRequest(http.MethodGet, "/api/v1/oauth?state="+state, nil)
			request.AddCookie(cookies[0])
			Expect(HasOAuthStateCookie(request, state)).To(BeTrue())
			Expect(HasOAuthStateCookie(request, "fedcba9876543210fedcba9876543210")).To(BeFalse())
		})

		It("rejects malformed state values", func() {
			writer := httptest.NewRecorder()
			Expect(SetOAuthStateCookie(writer, "not-a-state")).To(BeFalse())
			Expect(HasOAuthStateCookie(httptest.NewRequest(http.MethodGet, "/api/v1/oauth", nil), "not-a-state")).To(BeFalse())
		})
	})

	Describe("ValidateReturnURL", func() {
		It("should allow URLs in the allowlist", func() {
			// The default allowlist includes localhost URLs
			Expect(ValidateReturnURL("http://localhost:8080/#!/src")).ToNot(BeEmpty())
			Expect(ValidateReturnURL("http://localhost:3000/settings/sources")).ToNot(BeEmpty())
		})

		It("should reject URLs not in the allowlist", func() {
			Expect(ValidateReturnURL("http://evil.com/steal")).To(BeEmpty())
			Expect(ValidateReturnURL("https://phishing.site/login")).To(BeEmpty())
		})

		It("should reject empty URLs", func() {
			Expect(ValidateReturnURL("")).To(BeEmpty())
		})
	})

	Describe("SanitizeReturnURL", func() {
		It("should allow same-origin relative paths", func() {
			Expect(SanitizeReturnURL("/")).To(Equal("/"))
			Expect(SanitizeReturnURL("/recipes")).To(Equal("/recipes"))
			Expect(SanitizeReturnURL("/my-recipes?foo=bar")).To(Equal("/my-recipes?foo=bar"))
		})

		It("should allow empty string (falls back to / later)", func() {
			Expect(SanitizeReturnURL("")).To(Equal(""))
		})

		It("should reject absolute and protocol-relative URLs not in the allowlist", func() {
			Expect(SanitizeReturnURL("https://evil.example/phish")).To(BeEmpty())
			Expect(SanitizeReturnURL("//evil.example")).To(BeEmpty())
			Expect(SanitizeReturnURL("http://evil.example")).To(BeEmpty())
		})

		It("should reject backslashes and control characters", func() {
			Expect(SanitizeReturnURL("/\\evil.example")).To(BeEmpty())
			Expect(SanitizeReturnURL("/recipes\x00")).To(BeEmpty())
		})

		It("should allow allowlisted absolute URLs", func() {
			Expect(SanitizeReturnURL("http://localhost:8080/#!/src")).To(Equal("http://localhost:8080/#!/src"))
		})
	})

	Describe("CreateState", func() {
		It("should sanitize the return URL stored in the state", func() {
			state := States.CreateState("https://evil.example/phish", false)
			Expect(state).ToNot(BeNil())
			Expect(state.URL).To(BeEmpty())

			state = States.CreateState("/recipes", false)
			Expect(state).ToNot(BeNil())
			Expect(state.URL).To(Equal("/recipes"))
		})
	})

	Describe("newAccountSourceState", func() {
		It("should create a state with all required fields", func() {
			accountID := models.AccID(uuid.New())
			sourceID := uuid.New().String()
			url := "http://return.url"

			state := newAccountSourceState(url, false, "test-state", accountID, sourceID, models.GoogleDriveSource)

			Expect(state.StateString).To(Equal("test-state"))
			Expect(state.URL).To(Equal(url))
			Expect(state.Signup).To(BeFalse())
			Expect(state.AccountID).To(Equal(accountID))
			Expect(state.SourceID).To(Equal(sourceID))
			Expect(state.SourceType).To(Equal(models.GoogleDriveSource))
			Expect(state.IsAccountSpecific()).To(BeTrue())
		})
	})
})
