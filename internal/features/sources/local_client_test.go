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
		srcID   SourceID
	)

	BeforeEach(func() {
		baseDir = GinkgoT().TempDir()
		config.Config.SetDefault(LocalDefaultDirectoryCfg, baseDir)
		accID = models.AccID(uuid.New())
		srcID = SourceID(uuid.New())
	})

	AfterEach(func() {
		// restore the production default so other specs are unaffected
		config.Config.SetDefault(LocalDefaultDirectoryCfg, "data/local")
	})

	accountBase := func() string {
		return filepath.Join(baseDir, uuid.UUID(accID).String())
	}

	sourceDir := func(id SourceID) string {
		return filepath.Join(accountBase(), uuid.UUID(id).String())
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

	Describe("SetRootDirectoryForSource", func() {
		It("registers the source's dedicated directory and creates it", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			root, err := c.GetRootDirectoryForSource(accID, srcID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(sourceDir(srcID)))

			info, err := os.Stat(sourceDir(srcID))
			Expect(err).ToNot(HaveOccurred())
			Expect(info.IsDir()).To(BeTrue())
		})

		It("registers a custom relative directory under the account base", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, "recipes")).To(Succeed())

			root, err := c.GetRootDirectoryForSource(accID, srcID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), "recipes")))
		})

		It("reports the source as connected and disconnects cleanly", func() {
			c := NewLocalClient()
			Expect(c.ConnectedForSource(accID, srcID)).To(BeFalse())

			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())
			Expect(c.ConnectedForSource(accID, srcID)).To(BeTrue())

			c.DisconnectSource(accID, srcID)
			Expect(c.ConnectedForSource(accID, srcID)).To(BeFalse())
		})
	})

	Describe("per-source isolation", func() {
		It("keeps two local sources of one account independent", func() {
			c := NewLocalClient()
			otherSrcID := SourceID(uuid.New())
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())
			Expect(c.SetRootDirectoryForSource(accID, otherSrcID, otherSrcID.String())).To(Succeed())

			root, err := c.GetRootDirectoryForSource(accID, srcID)
			Expect(err).ToNot(HaveOccurred())
			otherRoot, err := c.GetRootDirectoryForSource(accID, otherSrcID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).ToNot(Equal(otherRoot))

			// Export into one source only
			n, err := c.ExportRecipesForSource(accID, srcID, []*models.Recipe{{Name: "Pancakes"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(1))

			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(1)))
			Expect(c.RecipesForSource(accID, otherSrcID).Num()).To(Equal(int64(0)))
		})
	})

	Describe("ExportRecipesForSource", func() {
		It("errors when no source is configured", func() {
			c := NewLocalClient()

			n, err := c.ExportRecipesForSource(accID, srcID, []*models.Recipe{{Name: "Pancakes"}})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not configured"))
			Expect(n).To(Equal(0))
		})

		It("writes one JSON file per recipe into the source directory", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			n, err := c.ExportRecipesForSource(accID, srcID, []*models.Recipe{{Name: "Pancakes"}, {Name: "Waffles"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(2))

			entries, err := os.ReadDir(sourceDir(srcID))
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
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			// Load the (empty) cache first - this is what a sync or a
			// source view does before any file was exported
			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(0)))

			n, err := c.ExportRecipesForSource(accID, srcID, []*models.Recipe{
				{ID: models.NewConsistentRecipeID("pancakes"), Name: "Pancakes"},
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(1))

			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(1)))
		})

		It("sees files added to the directory after RefreshSource", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())
			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(0)))

			// Simulate a recipe file appearing outside of the app
			id := models.NewConsistentRecipeID("external")
			content := `{"id":"` + id.String() + `","name":"External Recipe"}`
			Expect(os.WriteFile(filepath.Join(sourceDir(srcID), "external.json"), []byte(content), 0600)).To(Succeed())

			// The cache is stale until the next sync refreshes it
			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(0)))
			Expect(c.RefreshSource(accID, srcID)).To(Succeed())
			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(1)))
		})

		It("round-trips an exported recipe through List", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			id := models.NewConsistentRecipeID("roundtrip")
			_, err := c.ExportRecipesForSource(accID, srcID, []*models.Recipe{{
				ID:       id,
				Name:     "Roundtrip",
				Servings: 2,
			}})
			Expect(err).ToNot(HaveOccurred())

			listed := c.RecipesForSource(accID, srcID).List()
			Expect(listed).To(HaveLen(1))
			Expect(listed[0].ID).To(Equal(id))
			Expect(listed[0].Name).To(Equal("Roundtrip"))
			Expect(listed[0].Servings).To(Equal(int8(2)))
			// Source recipes are owned by the account they belong to
			Expect(listed[0].Owner).To(Equal(accID))
		})
	})

	Describe("folder deletion guards", func() {
		It("deletes a directory inside the account base", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			Expect(c.DeleteSourceDirectory(accID, sourceDir(srcID))).To(Succeed())
			_, err := os.Stat(sourceDir(srcID))
			Expect(os.IsNotExist(err)).To(BeTrue())
		})

		It("refuses to delete a directory outside the account base", func() {
			c := NewLocalClient()
			outside := filepath.Join(baseDir, "other-account")
			Expect(os.MkdirAll(outside, 0750)).To(Succeed())

			Expect(c.DeleteSourceDirectory(accID, outside)).ToNot(Succeed())
			_, err := os.Stat(outside)
			Expect(err).ToNot(HaveOccurred()) // still there
		})

		It("deletes the account base directory", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())

			Expect(c.DeleteAccountDirectory(accID)).To(Succeed())
			_, err := os.Stat(accountBase())
			Expect(os.IsNotExist(err)).To(BeTrue())
		})
	})

	Describe("localSourceClient adapter", func() {
		It("routes SourceClient calls to the bound source and rejects other accounts", func() {
			c := NewLocalClient()
			Expect(c.SetRootDirectoryForSource(accID, srcID, srcID.String())).To(Succeed())
			client := NewLocalSourceClient(c, accID, srcID)

			Expect(client.ConnectedForAccount(accID)).To(BeTrue())
			Expect(client.ConnectedForAccount(models.AccID(uuid.New()))).To(BeFalse())
			Expect(client.RecipesForAccount(accID)).ToNot(BeNil())
			Expect(client.RecipesForAccount(models.AccID(uuid.New()))).To(BeNil())

			n, err := client.ExportRecipesForAccount(accID, []*models.Recipe{{Name: "Pancakes"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(1))
			Expect(c.RecipesForSource(accID, srcID).Num()).To(Equal(int64(1)))

			// Account mismatch is rejected
			_, err = client.ExportRecipesForAccount(models.AccID(uuid.New()), nil)
			Expect(err).To(HaveOccurred())
			Expect(client.ConnectOAuthForAccount(models.AccID(uuid.New()), "x")).To(HaveOccurred())
			Expect(client.RefreshForAccount(models.AccID(uuid.New()))).To(HaveOccurred())
			Expect(client.DisconnectAccount(models.AccID(uuid.New()))).To(HaveOccurred())

			Expect(client.DisconnectAccount(accID)).To(Succeed())
			Expect(client.ConnectedForAccount(accID)).To(BeFalse())
		})

		It("does not double-join an absolute stored path", func() {
			// earlier versions persisted absolute directories; passing one
			// back in must not join it under the account base again
			c := NewLocalClient()
			absolute := filepath.Join(accountBase(), "legacy")
			client := NewLocalSourceClient(c, accID, srcID)

			Expect(client.ConnectOAuthForAccount(accID, absolute)).To(Succeed())

			root, err := c.GetRootDirectoryForSource(accID, srcID)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(absolute))
		})
	})
})
