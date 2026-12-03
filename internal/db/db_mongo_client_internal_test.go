// SPDX-License-Identifier: MIT

package db

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("MongoDB URI sanitization", func() {
	It("removes credentials and query parameters before logging", func() {
		result := sanitizeMongoURI("mongodb://reader:password@mongo.example/recipes?authSource=admin&tls=true")

		Expect(result).To(Equal("mongodb://mongo.example/recipes"))
		Expect(result).ToNot(ContainSubstring("reader"))
		Expect(result).ToNot(ContainSubstring("password"))
		Expect(result).ToNot(ContainSubstring("authSource"))
	})

	It("does not log malformed MongoDB URIs", func() {
		Expect(sanitizeMongoURI("://bad uri")).To(Equal("<invalid MongoDB URI>"))
	})
})
