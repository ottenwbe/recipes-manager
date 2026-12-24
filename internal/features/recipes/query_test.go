// SPDX-License-Identifier: MIT

package recipes

import (
	"net/url"
	"strings"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/models"
)

var _ = Describe("query parsing", func() {

	Context("extractServings", func() {
		It("returns -1 when the parameter is absent", func() {
			servings, err := extractServings(url.Values{})
			Expect(err).ToNot(HaveOccurred())
			Expect(servings).To(Equal(int8(-1)))
		})

		It("parses a valid servings value", func() {
			servings, err := extractServings(url.Values{SERVINGS: {"4"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(servings).To(Equal(int8(4)))
		})

		It("rejects a non-numeric value", func() {
			_, err := extractServings(url.Values{SERVINGS: {"abc"}})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("abc"))
		})

		It("rejects a value outside the int8 range", func() {
			_, err := extractServings(url.Values{SERVINGS: {"999"}})
			Expect(err).To(HaveOccurred())
		})
	})

	Context("extractSearchString", func() {
		It("returns empty when the parameter is absent", func() {
			Expect(extractSearchString(url.Values{}, NAME)).To(BeEmpty())
		})

		It("returns the first value when present multiple times", func() {
			Expect(extractSearchString(url.Values{NAME: {"a", "b"}}, NAME)).To(Equal("a"))
		})
	})

	Context("extractIngredientSearchArray", func() {
		It("returns all ingredient values", func() {
			Expect(extractIngredientSearchArray(url.Values{INGREDIENT: {"flour", "sugar"}})).To(Equal([]string{"flour", "sugar"}))
		})

		It("returns empty when absent", func() {
			Expect(extractIngredientSearchArray(url.Values{})).To(BeEmpty())
		})
	})

	Context("extractOwner", func() {
		It("returns the nil UUID when absent", func() {
			owner, err := extractOwner(url.Values{})
			Expect(err).ToNot(HaveOccurred())
			Expect(owner).To(Equal(models.AccID(uuid.Nil)))
		})

		It("parses a valid uuid", func() {
			id := uuid.New()
			owner, err := extractOwner(url.Values{OWNER: {id.String()}})
			Expect(err).ToNot(HaveOccurred())
			Expect(owner).To(Equal(models.AccID(id)))
		})

		It("rejects an invalid uuid", func() {
			_, err := extractOwner(url.Values{OWNER: {"not-a-uuid"}})
			Expect(err).To(HaveOccurred())
		})
	})

	Context("extractSearchFilter", func() {
		It("builds a filter from all parameters", func() {
			id := uuid.New()
			filter, err := extractSearchFilter(url.Values{
				NAME:        {"cake"},
				DESCRIPTION: {"tasty"},
				INGREDIENT:  {"flour"},
				OWNER:       {id.String()},
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(filter.Name).To(Equal("cake"))
			Expect(filter.Description).To(Equal("tasty"))
			Expect(filter.Ingredient).To(Equal([]string{"flour"}))
			Expect(filter.Owner).To(Equal(models.AccID(id)))
		})

		It("rejects a name that is too long", func() {
			_, err := extractSearchFilter(url.Values{NAME: {strings.Repeat("a", MaxSearchQueryLength+1)}})
			Expect(err).To(HaveOccurred())
		})

		It("rejects a description that is too long", func() {
			_, err := extractSearchFilter(url.Values{DESCRIPTION: {strings.Repeat("a", MaxSearchQueryLength+1)}})
			Expect(err).To(HaveOccurred())
		})

		It("rejects an ingredient that is too long", func() {
			_, err := extractSearchFilter(url.Values{INGREDIENT: {strings.Repeat("a", MaxSearchQueryLength+1)}})
			Expect(err).To(HaveOccurred())
		})

		It("rejects an invalid owner", func() {
			_, err := extractSearchFilter(url.Values{OWNER: {"nope"}})
			Expect(err).To(HaveOccurred())
		})
	})
})
