// SPDX-License-Identifier: MIT

package server

import (
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/gin-gonic/gin"
)

var _ = Describe("securityHeadersMiddleware", func() {

	Context("response headers", func() {
		It("should set the security related headers", func() {
			g := &ginHandler{}
			handler := g.securityHeadersMiddleware()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/recipes", nil)
			handler(c)

			Expect(w.Header().Get("X-Content-Type-Options")).To(Equal("nosniff"))
			Expect(w.Header().Get("X-Frame-Options")).To(Equal("DENY"))
			Expect(w.Header().Get("X-XSS-Protection")).To(Equal("1; mode=block"))
			Expect(w.Header().Get("Referrer-Policy")).To(Equal("strict-origin-when-cross-origin"))
			Expect(w.Header().Get("Permissions-Policy")).To(Equal("geolocation=(), microphone=(), camera=()"))
			Expect(w.Header().Get("Cache-Control")).To(Equal("no-store, no-cache, must-revalidate, max-age=0"))
			Expect(w.Header().Get("Pragma")).To(Equal("no-cache"))
		})
	})
})
