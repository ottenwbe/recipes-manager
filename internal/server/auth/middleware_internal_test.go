// SPDX-License-Identifier: MIT

package auth

import (
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("isPathExempt", func() {

	prefixes := []string{"/api/v1/auth", "/api/v1/health"}
	getPrefixes := []string{"/api/v1/recipes"}

	It("exempts matching prefixes for all methods", func() {
		Expect(isPathExempt("/api/v1/auth/status", http.MethodGet, prefixes, getPrefixes)).To(BeTrue())
		Expect(isPathExempt("/api/v1/auth/keycloak/login", http.MethodPost, prefixes, getPrefixes)).To(BeTrue())
		Expect(isPathExempt("/api/v1/health", http.MethodGet, prefixes, getPrefixes)).To(BeTrue())
	})

	It("does not exempt other paths", func() {
		Expect(isPathExempt("/api/v1/sources", http.MethodGet, prefixes, getPrefixes)).To(BeFalse())
	})

	It("exempts GET requests on read-only prefixes", func() {
		Expect(isPathExempt("/api/v1/recipes", http.MethodGet, prefixes, getPrefixes)).To(BeTrue())
		Expect(isPathExempt("/api/v1/recipes/123", http.MethodGet, prefixes, getPrefixes)).To(BeTrue())
	})

	It("never exempts /api/v1/recipes/me, even for GET (requires auth)", func() {
		Expect(isPathExempt("/api/v1/recipes/me", http.MethodGet, prefixes, getPrefixes)).To(BeFalse())
		Expect(isPathExempt("/api/v1/recipes/me", http.MethodPost, prefixes, getPrefixes)).To(BeFalse())
	})

	It("does not exempt writes on read-only prefixes", func() {
		Expect(isPathExempt("/api/v1/recipes", http.MethodPost, prefixes, getPrefixes)).To(BeFalse())
		Expect(isPathExempt("/api/v1/recipes/123", http.MethodPut, prefixes, getPrefixes)).To(BeFalse())
		Expect(isPathExempt("/api/v1/recipes/123", http.MethodDelete, prefixes, getPrefixes)).To(BeFalse())
	})
})
