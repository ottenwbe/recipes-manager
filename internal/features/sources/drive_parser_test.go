// SPDX-License-Identifier: MIT

package sources

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	log "github.com/sirupsen/logrus"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"
)

var _ = Describe("drive parser", func() {

	var (
		recipeHTML          io.Reader
		expectedIngredients = []models.Ingredients{
			{Name: "Something", Amount: 150, Unit: "g"},
			{Name: "Others", Amount: 2, Unit: "parts"},
			{Name: "Flour", Amount: -1, Unit: ""},
		}
		expectedID     = models.NewRecipeID()
		expectedRecipe = &models.Recipe{
			ID:          expectedID,
			Name:        "TestRecipe",
			Ingredients: expectedIngredients,
			Description: "\nDo sth.\n\nAnd sth else.\n\nAnd some salad.",
			PictureLink: []string{"IMG_20141227_132212.jpg"},
			Servings:    1,
		}
	)

	const recipeFile = "fixtures/default-recipe.html"

	BeforeEach(func() {
		var err error
		recipeHTML, err = os.Open(recipeFile)
		if err != nil {
			log.WithError(err).Println("Error reading file ...")
			Fail(fmt.Sprintf("Error reading fixtures/default-recipe.html %v", recipeFile))
		}
	})

	It("parses the default recipe's html and returns a valid *Recipe", func() {
		recipe, _, err := ParseRecipe(recipeHTML, expectedID)
		Expect(err).To(BeNil())
		Expect(recipe).To(Equal(expectedRecipe))
		//Expect(pictures).To(Equal(expectedPicture))
	})

	It("returns an error when no valid recipe is present in html", func() {
		_, _, err := ParseRecipe(strings.NewReader("<html>"), expectedID)
		Expect(err).ToNot(BeNil())
	})
})

var _ = Describe("drive parser picture limits", func() {

	It("caps the number of fetched and stored pictures per recipe", func() {
		allowLoopbackForTest() // defined in images_test.go
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("fakepng"))
		}))
		GinkgoT().Cleanup(server.Close)

		var imgs strings.Builder
		total := maxPicturesPerRecipe + 5
		for i := 0; i < total; i++ {
			fmt.Fprintf(&imgs, `<img alt="pic-%d" src="%s/img%d.png">`, i, server.URL, i)
		}
		// Images before the instructions heading so the parser ends in the
		// description state required for a valid recipe.
		html := "<html><body><p>Recipe</p>" + imgs.String() + "<h1>" +
			config.Config.GetString(DriveRecipeInstructionsTitle) +
			"</h1><p>Steps</p></body></html>"

		recipe, pictures, err := ParseRecipe(strings.NewReader(html), models.NewRecipeID())
		Expect(err).ToNot(HaveOccurred())
		Expect(pictures).To(HaveLen(maxPicturesPerRecipe))
		// Links are still recorded for all images; only fetching/storing is capped.
		Expect(recipe.PictureLink).To(HaveLen(total))
		Expect(requests).To(Equal(maxPicturesPerRecipe))
	})
})
