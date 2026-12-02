// SPDX-License-Identifier: MIT

package server

import (
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/gin-gonic/gin"
)

var _ = Describe("corsMiddleware", func() {

	Context("with wildcard origin configuration", func() {
		It("should answer with the wildcard and never echo the request origin", func() {
			g := &ginHandler{corsOrigin: "*"}
			handler := g.corsMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/recipes", nil)
			c.Request.Header.Set("Origin", "http://evil.example.com")
			handler(c)

			Expect(w.Header().Get("Access-Control-Allow-Origin")).To(Equal("*"))
		})

		It("should not set Access-Control-Allow-Credentials for a wildcard origin", func() {
			g := &ginHandler{corsOrigin: "*"}
			handler := g.corsMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/recipes", nil)
			c.Request.Header.Set("Origin", "http://evil.example.com")
			handler(c)

			// Credentials + arbitrary origins would allow credentialed CSRF
			Expect(w.Header().Get("Access-Control-Allow-Credentials")).To(BeEmpty())
		})
	})

	Context("with configured origin", func() {
		It("should allow requests from the configured origin with credentials", func() {
			g := &ginHandler{corsOrigin: "http://localhost:3000"}
			handler := g.corsMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/recipes", nil)
			c.Request.Header.Set("Origin", "http://localhost:3000")
			handler(c)

			Expect(w.Header().Get("Access-Control-Allow-Origin")).To(Equal("http://localhost:3000"))
			Expect(w.Header().Get("Access-Control-Allow-Credentials")).To(Equal("true"))
		})

		It("should forbid requests from a non allowed origin", func() {
			g := &ginHandler{corsOrigin: "http://localhost:3000"}
			handler := g.corsMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/recipes", nil)
			c.Request.Header.Set("Origin", "http://evil.example.com")
			handler(c)

			Expect(w.Code).To(Equal(http.StatusForbidden))
		})
	})

	Context("preflight requests", func() {
		It("should answer an OPTIONS preflight request with status 204", func() {
			g := &ginHandler{corsOrigin: "*"}
			handler := g.corsMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodOptions, "/api/v1/recipes", nil)
			c.Request.Header.Set("Origin", "http://localhost:3000")
			c.Request.Header.Set("Access-Control-Request-Method", http.MethodGet)
			handler(c)

			Expect(w.Code).To(Equal(http.StatusNoContent))
			Expect(w.Header().Get("Access-Control-Allow-Methods")).NotTo(BeEmpty())
		})
	})
})
