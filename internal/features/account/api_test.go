// SPDX-License-Identifier: MIT

package account_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/internal/server"
)

// apiBaseURL returns the base URL of the test server based on the configured
// server address (html.address), so tests do not depend on a hardcoded port.
func apiBaseURL() string {
	addr := config.Config.GetString(server.AddressCfg)
	if strings.HasPrefix(addr, ":") {
		return "http://localhost" + addr
	}
	return "http://" + addr
}

var (
	database  db.DB
	appServer *server.Server
	handler   server.Handler
)

// waitForServer polls the auth status endpoint until the test server is ready
func waitForServer() {
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := http.Get(apiBaseURL() + "/api/v1/auth/status")
		if err == nil {
			resp.Body.Close()
			return
		}
		if time.Now().After(deadline) {
			Fail("timed out waiting for the auth test server to be ready")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var _ = Describe("Keycloak API", func() {
	BeforeEach(func() {
		handler = server.NewHandler("*")
		addr := config.Config.GetString(db.RecipeDBHostCfg)
		var err error
		database, err = db.NewDatabaseClient(addr)
		Expect(err).ToNot(HaveOccurred())
	})

	AfterEach(func() {
		if appServer != nil {
			err := appServer.Close()
			if err != nil {
				Fail(err.Error())
			}
			appServer = nil
		}
		if database != nil {
			err := database.Close()
			if err != nil {
				Fail(err.Error())
			}
			database = nil
		}
	})

	Context("Keycloak Disabled", func() {
		It("disables keycloak endpoints (by default)", func() {

			account.AddAuthAPIsToHandler(handler, account.NewMongoAccountRepository(database, config.Config), nil, nil, config.Config)
			appServer = server.NewServerWithAddress(handler)
			appServer.Run()
			waitForServer()

			resp, err := http.Get(apiBaseURL() + "/api/v1/auth/keycloak/token")

			Expect(err).To(BeNil())
			Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
			resp.Body.Close()
		})
	})

	Context("Auth Status", func() {
		It("returns disabled status when keycloak is disabled", func() {
			account.AddAuthAPIsToHandler(handler, account.NewMongoAccountRepository(database, config.Config), nil, nil, config.Config)
			appServer = server.NewServerWithAddress(handler)
			appServer.Run()
			waitForServer()

			resp, err := http.Get(apiBaseURL() + "/api/v1/auth/status")

			Expect(err).To(BeNil())
			Expect(resp.StatusCode).To(Equal(http.StatusOK))

			var status account.AuthStatusResponse
			err = json.NewDecoder(resp.Body).Decode(&status)
			Expect(err).ToNot(HaveOccurred())
			Expect(status.KeycloakEnabled).To(BeFalse())
			Expect(status.Authenticated).To(BeFalse())
			resp.Body.Close()
		})
	})

	// Test signup
	// Test login
	// Test logout
	// Test getting a token

})
