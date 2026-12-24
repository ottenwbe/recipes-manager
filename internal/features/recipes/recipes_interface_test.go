// SPDX-License-Identifier: MIT

package recipes

import (
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Compile-time interface compliance: the only RecipeStore implementation.
var _ RecipeStore = (*MongoRecipeStore)(nil)
var _ Recipes = (*MongoRecipeStore)(nil)

var _ = Describe("recipes interfaces", func() {
	It("ErrNotFoundOrNotOwned is a stable sentinel usable with errors.Is", func() {
		Expect(errors.Is(ErrNotFoundOrNotOwned, ErrNotFoundOrNotOwned)).To(BeTrue())
		Expect(ErrNotFoundOrNotOwned.Error()).To(Equal("recipe not found or not owned by the account"))
	})
})
