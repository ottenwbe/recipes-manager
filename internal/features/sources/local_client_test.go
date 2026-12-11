// SPDX-License-Identifier: MIT

package sources

import (
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("LocalClient", func() {
	var (
		baseDir string
		accID   models.AccID
	)

	BeforeEach(func() {
		baseDir = GinkgoT().TempDir()
		config.Config.SetDefault(LocalDefaultDirectoryCfg, baseDir)
		accID = models.AccID(uuid.New())
	})

	AfterEach(func() {
		// restore the production default so other specs are unaffected
		config.Config.SetDefault(LocalDefaultDirectoryCfg, "data/local")
	})

	accountBase := func() string {
		return filepath.Join(baseDir, uuid.UUID(accID).String())
	}

	Describe("resolveAccountRoot", func() {
		It("selects the account base directory for an empty path", func() {
			Expect(resolveAccountRoot(accID, "")).To(Equal(accountBase()))
		})

		It("resolves a relative path under the account base directory", func() {
			Expect(resolveAccountRoot(accID, "recipes")).To(Equal(filepath.Join(accountBase(), "recipes")))
		})

		It("falls back to the account base for a relative path escaping via ..", func() {
			Expect(resolveAccountRoot(accID, filepath.Join("..", "..", "etc"))).To(Equal(accountBase()))
		})

		It("accepts an absolute path contained in the account base directory", func() {
			legacy := filepath.Join(accountBase(), "legacy")
			Expect(resolveAccountRoot(accID, legacy)).To(Equal(legacy))
		})

		It("falls back to the account base for an absolute path outside it", func() {
			Expect(resolveAccountRoot(accID, "/etc/recipes")).To(Equal(accountBase()))
		})
	})

	Describe("SetRootDirectory", func() {
		It("registers the account base directory for an empty path without doubling the join", func() {
			c := NewLocalClient()
			c.SetRootDirectory(accID, "")

			root, err := c.GetRootDirectory(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(accountBase()))
		})

		It("registers a custom relative directory under the account base", func() {
			c := NewLocalClient()
			c.SetRootDirectory(accID, "recipes")

			root, err := c.GetRootDirectory(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), "recipes")))
		})

		It("reports the account as connected and disconnects cleanly", func() {
			c := NewLocalClient()
			Expect(c.ConnectedForAccount(accID)).To(BeFalse())

			c.SetRootDirectory(accID, "")
			Expect(c.ConnectedForAccount(accID)).To(BeTrue())

			Expect(c.DisconnectAccount(accID)).To(Succeed())
			Expect(c.ConnectedForAccount(accID)).To(BeFalse())
		})
	})

	Describe("ConnectOAuthForAccount", func() {
		It("does not double-join an absolute stored path", func() {
			// earlier versions persisted absolute directories; passing one
			// back in must not join it under the account base again
			c := NewLocalClient()
			absolute := filepath.Join(accountBase(), "legacy")

			Expect(c.ConnectOAuthForAccount(accID, absolute)).To(Succeed())

			root, err := c.GetRootDirectory(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(absolute))
		})

		It("resolves a relative code under the account base directory", func() {
			c := NewLocalClient()

			Expect(c.ConnectOAuthForAccount(accID, "my-recipes")).To(Succeed())

			root, err := c.GetRootDirectory(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), "my-recipes")))
		})
	})

	Describe("ExportRecipesForAccount", func() {
		It("errors when no root is configured for the account", func() {
			c := NewLocalClient()

			n, err := c.ExportRecipesForAccount(accID, []*models.Recipe{{Name: "Pancakes"}})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not configured"))
			Expect(n).To(Equal(0))
		})

		It("writes one JSON file per recipe into the account root", func() {
			c := NewLocalClient()
			c.SetRootDirectory(accID, "")

			n, err := c.ExportRecipesForAccount(accID, []*models.Recipe{{Name: "Pancakes"}, {Name: "Waffles"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(2))

			entries, err := os.ReadDir(accountBase())
			Expect(err).ToNot(HaveOccurred())
			jsonFiles := 0
			for _, entry := range entries {
				if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" {
					jsonFiles++
				}
			}
			Expect(jsonFiles).To(Equal(2))
		})
	})

	Describe("cache freshness", func() {
		It("sees recipes exported after the cache was already loaded", func() {
			// Regression test: the directory listing used to be cached
			// once (sync.Once) and never invalidated, so an export after
			// the first read was invisible to subsequent imports.
			c := NewLocalClient()
			c.SetRootDirectory(accID, "")

			// Load the (empty) cache first - this is what a sync or a
			// source view does before any file was exported
			Expect(c.RecipesForAccount(accID).Num()).To(Equal(int64(0)))

			n, err := c.ExportRecipesForAccount(accID, []*models.Recipe{
				{ID: models.NewConsistentRecipeID("pancakes"), Name: "Pancakes"},
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(1))

			Expect(c.RecipesForAccount(accID).Num()).To(Equal(int64(1)))
		})

		It("sees files added to the directory after RefreshForAccount", func() {
			c := NewLocalClient()
			c.SetRootDirectory(accID, "")
			Expect(c.RecipesForAccount(accID).Num()).To(Equal(int64(0)))

			// Simulate a recipe file appearing outside of the app
			id := models.NewConsistentRecipeID("external")
			content := `{"id":"` + id.String() + `","name":"External Recipe"}`
			Expect(os.WriteFile(filepath.Join(accountBase(), "external.json"), []byte(content), 0600)).To(Succeed())

			// The cache is stale until the next sync refreshes it
			Expect(c.RecipesForAccount(accID).Num()).To(Equal(int64(0)))
			Expect(c.RefreshForAccount(accID)).To(Succeed())
			Expect(c.RecipesForAccount(accID).Num()).To(Equal(int64(1)))
		})

		It("round-trips an exported recipe through List", func() {
			c := NewLocalClient()
			c.SetRootDirectory(accID, "")

			id := models.NewConsistentRecipeID("roundtrip")
			_, err := c.ExportRecipesForAccount(accID, []*models.Recipe{{
				ID:       id,
				Name:     "Roundtrip",
				Servings: 2,
			}})
			Expect(err).ToNot(HaveOccurred())

			listed := c.RecipesForAccount(accID).List()
			Expect(listed).To(HaveLen(1))
			Expect(listed[0].ID).To(Equal(id))
			Expect(listed[0].Name).To(Equal("Roundtrip"))
			Expect(listed[0].Servings).To(Equal(int8(2)))
			// Source recipes are owned by the account they belong to
			Expect(listed[0].Owner).To(Equal(accID))
		})
	})
})
