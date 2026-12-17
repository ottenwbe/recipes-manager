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

// mockAccountSourceRepository is an in-memory AccountSourceRepository for tests
type mockAccountSourceRepository struct {
	byKey map[string]*models.AccountSource
	next  int
}

func newMockAccountSourceRepository() *mockAccountSourceRepository {
	return &mockAccountSourceRepository{byKey: make(map[string]*models.AccountSource)}
}

func keyOf(accountID models.AccID, sourceID string) string {
	return uuid.UUID(accountID).String() + "|" + sourceID
}

func (m *mockAccountSourceRepository) GetAccountSources(accountID models.AccID) ([]*models.AccountSource, error) {
	var result []*models.AccountSource
	for k, v := range m.byKey {
		if v.AccountID == accountID {
			result = append(result, v)
			_ = k
		}
	}
	return result, nil
}

func (m *mockAccountSourceRepository) GetAccountSource(accountID models.AccID, sourceID string) (*models.AccountSource, error) {
	if v, ok := m.byKey[keyOf(accountID, sourceID)]; ok {
		return v, nil
	}
	return nil, nil
}

func (m *mockAccountSourceRepository) CreateAccountSource(accountSource *models.AccountSource) error {
	m.byKey[keyOf(accountSource.AccountID, accountSource.SourceID)] = accountSource
	return nil
}

func (m *mockAccountSourceRepository) UpdateAccountSource(accountSource *models.AccountSource) error {
	m.byKey[keyOf(accountSource.AccountID, accountSource.SourceID)] = accountSource
	return nil
}

func (m *mockAccountSourceRepository) DeleteAccountSource(accountID models.AccID, sourceID string) error {
	delete(m.byKey, keyOf(accountID, sourceID))
	return nil
}

func (m *mockAccountSourceRepository) GetAccountSourceByID(id models.AccID) (*models.AccountSource, error) {
	for _, v := range m.byKey {
		if v.ID == id {
			return v, nil
		}
	}
	return nil, nil
}

var _ = Describe("AccountSourceService", func() {
	var (
		repo    *mockAccountSourceRepository
		service *DefaultAccountSourceService
		accID   = models.AccID(uuid.New())
	)

	BeforeEach(func() {
		repo = newMockAccountSourceRepository()
		service = NewAccountSourceService(repo, nil, nil, nil) // nil drive client, local client, and sources must be tolerated
	})

	Describe("CreateAccountSource", func() {
		It("creates a mapping owned by the account with a fresh source ID", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "My Drive")
			Expect(err).ToNot(HaveOccurred())
			Expect(as.AccountID).To(Equal(accID))
			Expect(as.Type).To(Equal(models.GoogleDriveSource))
			Expect(as.Name).To(Equal("My Drive"))
			Expect(as.SourceID).ToNot(BeEmpty())
			Expect(as.Enabled).To(BeTrue())
			Expect(as.SyncStatus).To(Equal(models.SyncStatusUnknown))

			// persisted and retrievable, scoped by account
			fetched, err := service.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(fetched).ToNot(BeNil())

			// not visible to another account
			other, err := service.GetAccountSource(models.AccID(uuid.New()), as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(other).To(BeNil())
		})
	})

	Describe("UpdateAccountSource", func() {
		It("applies name/enabled updates", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "old")
			Expect(err).ToNot(HaveOccurred())

			updated, err := service.UpdateAccountSource(accID, as.SourceID, map[string]interface{}{
				"name":    "new",
				"enabled": false,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(updated.Name).To(Equal("new"))
			Expect(updated.Enabled).To(BeFalse())
		})

		It("fails for a source of another account", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "mine")
			Expect(err).ToNot(HaveOccurred())

			_, err = service.UpdateAccountSource(models.AccID(uuid.New()), as.SourceID, map[string]interface{}{"name": "hacked"})
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("DeleteAccountSource", func() {
		It("removes the mapping and tolerates a nil drive client", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "x")
			Expect(err).ToNot(HaveOccurred())

			Expect(service.DeleteAccountSource(accID, as.SourceID)).To(Succeed())
			fetched, err := service.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(fetched).To(BeNil())
		})
	})

	Describe("DeleteAllAccountSources (account deletion cascade)", func() {
		It("removes all of the account's sources", func() {
			_, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "a")
			Expect(err).ToNot(HaveOccurred())
			_, err = service.CreateAccountSource(accID, models.GoogleDriveSource, "b")
			Expect(err).ToNot(HaveOccurred())
			other := models.AccID(uuid.New())
			_, err = service.CreateAccountSource(other, models.GoogleDriveSource, "foreign")
			Expect(err).ToNot(HaveOccurred())

			Expect(service.DeleteAllAccountSources(accID)).To(Succeed())

			list, err := service.GetAccountSources(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(list).To(BeEmpty())

			// other account untouched
			foreign, err := service.GetAccountSources(other)
			Expect(err).ToNot(HaveOccurred())
			Expect(foreign).To(HaveLen(1))
		})
	})

	Describe("StartOAuthFlow", func() {
		It("rejects an empty redirect URL", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "test")
			Expect(err).ToNot(HaveOccurred())
			_, err = service.StartOAuthFlow(accID, as.SourceID, "")
			Expect(err).To(HaveOccurred())
		})

		It("rejects a redirect URL that is not on the allowlist (open redirect)", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "test")
			Expect(err).ToNot(HaveOccurred())
			_, err = service.StartOAuthFlow(accID, as.SourceID, "http://evil.example.com/steal")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("allowlist"))
		})
	})

	Describe("GetSyncStatus", func() {
		It("returns the stored status and errors for unknown sources", func() {
			as, err := service.CreateAccountSource(accID, models.GoogleDriveSource, "x")
			Expect(err).ToNot(HaveOccurred())

			status, err := service.GetSyncStatus(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(status).To(Equal(models.SyncStatusUnknown))

			_, err = service.GetSyncStatus(accID, "does-not-exist")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Local sources", func() {
		var (
			localClient *LocalClient
			localSvc    *DefaultAccountSourceService
			baseDir     string
		)

		BeforeEach(func() {
			baseDir = GinkgoT().TempDir()
			config.Config.SetDefault(LocalDefaultDirectoryCfg, baseDir)
			localClient = NewLocalClient()
			localSvc = NewAccountSourceService(repo, nil, localClient, NewSources())
		})

		AfterEach(func() {
			// restore the production default so other specs are unaffected
			config.Config.SetDefault(LocalDefaultDirectoryCfg, "data/local")
		})

		accountBase := func() string {
			return filepath.Join(baseDir, uuid.UUID(accID).String())
		}

		It("CreateAccountSource registers the source's dedicated directory", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())

			sid, err := SourceIDFromString(as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			root, err := localClient.GetRootDirectoryForSource(accID, sid)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), as.SourceID)))

			// the persisted config selects the same directory
			fetched, err := localSvc.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(fetched.Config["directory"]).To(Equal(as.SourceID))

			// the folder is created eagerly
			info, err := os.Stat(root)
			Expect(err).ToNot(HaveOccurred())
			Expect(info.IsDir()).To(BeTrue())
		})

		It("CompleteOAuthFlow stores a relative directory and resolves it under the account base", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())

			Expect(localSvc.CompleteOAuthFlow(accID, as.SourceID, "/my-recipes")).To(Succeed())

			fetched, err := localSvc.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(fetched.Config["directory"]).To(Equal("my-recipes"))

			sid, err := SourceIDFromString(as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			root, err := localClient.GetRootDirectoryForSource(accID, sid)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), "my-recipes")))
		})

		It("CompleteOAuthFlow with an empty code keeps the stored dedicated directory", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())

			Expect(localSvc.CompleteOAuthFlow(accID, as.SourceID, "")).To(Succeed())

			fetched, err := localSvc.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(fetched.Config["directory"]).To(Equal(as.SourceID))

			sid, err := SourceIDFromString(as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			root, err := localClient.GetRootDirectoryForSource(accID, sid)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(filepath.Join(accountBase(), as.SourceID)))
		})

		It("ExportRecipes re-derives the root from the persisted config after a restart", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())
			Expect(localSvc.CompleteOAuthFlow(accID, as.SourceID, "my-recipes")).To(Succeed())

			// simulate a restart: fresh in-memory clients, same persistence
			freshClient := NewLocalClient()
			freshSvc := NewAccountSourceService(repo, nil, freshClient, NewSources())

			n, err := freshSvc.ExportRecipes(accID, as.SourceID, []*models.Recipe{{Name: "Pancakes"}})
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(1))

			// exported into the persisted custom directory
			_, err = os.Stat(filepath.Join(accountBase(), "my-recipes", "Pancakes.json"))
			Expect(err).ToNot(HaveOccurred())
		})

		It("ExportRecipes accepts an absolute directory contained in the account base", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())

			absolute := filepath.Join(accountBase(), "custom")
			fetched, err := localSvc.GetAccountSource(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			fetched.Config["directory"] = absolute
			Expect(repo.UpdateAccountSource(fetched)).To(Succeed())

			freshClient := NewLocalClient()
			freshSvc := NewAccountSourceService(repo, nil, freshClient, NewSources())

			n, err := freshSvc.ExportRecipes(accID, as.SourceID, nil)
			Expect(err).ToNot(HaveOccurred())
			Expect(n).To(Equal(0))

			sid, err := SourceIDFromString(as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			root, err := freshClient.GetRootDirectoryForSource(accID, sid)
			Expect(err).ToNot(HaveOccurred())
			Expect(root).To(Equal(absolute))
		})

		It("TriggerSync re-registers the local client with the persisted directory after a restart", func() {
			as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
			Expect(err).ToNot(HaveOccurred())
			Expect(localSvc.CompleteOAuthFlow(accID, as.SourceID, "my-recipes")).To(Succeed())

			freshClient := NewLocalClient()
			freshSvc := NewAccountSourceService(repo, nil, freshClient, NewSources())

			Expect(freshSvc.TriggerSync(accID, as.SourceID)).To(Succeed())

			status, err := freshSvc.GetSyncStatus(accID, as.SourceID)
			Expect(err).ToNot(HaveOccurred())
			Expect(status).To(Equal(models.SyncStatusSynced))
		})

		Describe("folder deletion", func() {
			It("deletes the source's folder", func() {
				as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
				Expect(err).ToNot(HaveOccurred())

				dir := filepath.Join(accountBase(), as.SourceID)
				Expect(os.WriteFile(filepath.Join(dir, "Pancakes.json"), []byte("{}"), 0600)).To(Succeed())

				Expect(localSvc.DeleteAccountSource(accID, as.SourceID)).To(Succeed())

				_, err = os.Stat(dir)
				Expect(os.IsNotExist(err)).To(BeTrue())
			})

			It("deletes the account base directory when it was the last local source", func() {
				as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "Local files")
				Expect(err).ToNot(HaveOccurred())

				Expect(localSvc.DeleteAccountSource(accID, as.SourceID)).To(Succeed())

				_, err = os.Stat(accountBase())
				Expect(os.IsNotExist(err)).To(BeTrue())
			})

			It("keeps the folder of a remaining local source", func() {
				first, err := localSvc.CreateAccountSource(accID, models.LocalSource, "first")
				Expect(err).ToNot(HaveOccurred())
				second, err := localSvc.CreateAccountSource(accID, models.LocalSource, "second")
				Expect(err).ToNot(HaveOccurred())

				Expect(localSvc.DeleteAccountSource(accID, first.SourceID)).To(Succeed())

				// first source's folder is gone
				_, err = os.Stat(filepath.Join(accountBase(), first.SourceID))
				Expect(os.IsNotExist(err)).To(BeTrue())

				// second source's folder and the account base remain
				info, err := os.Stat(filepath.Join(accountBase(), second.SourceID))
				Expect(err).ToNot(HaveOccurred())
				Expect(info.IsDir()).To(BeTrue())
				_, err = os.Stat(accountBase())
				Expect(err).ToNot(HaveOccurred())
			})

			It("keeps a folder still used by another source (shared-directory guard)", func() {
				first, err := localSvc.CreateAccountSource(accID, models.LocalSource, "first")
				Expect(err).ToNot(HaveOccurred())
				second, err := localSvc.CreateAccountSource(accID, models.LocalSource, "second")
				Expect(err).ToNot(HaveOccurred())

				// point both sources at the same directory
				secondFetched, err := localSvc.GetAccountSource(accID, second.SourceID)
				Expect(err).ToNot(HaveOccurred())
				secondFetched.Config["directory"] = first.SourceID
				Expect(repo.UpdateAccountSource(secondFetched)).To(Succeed())

				Expect(localSvc.DeleteAccountSource(accID, first.SourceID)).To(Succeed())

				// the shared folder survives, and so does the account base
				info, err := os.Stat(filepath.Join(accountBase(), first.SourceID))
				Expect(err).ToNot(HaveOccurred())
				Expect(info.IsDir()).To(BeTrue())
				_, err = os.Stat(accountBase())
				Expect(err).ToNot(HaveOccurred())
			})

			It("never deletes a directory escaping the account base", func() {
				as, err := localSvc.CreateAccountSource(accID, models.LocalSource, "x")
				Expect(err).ToNot(HaveOccurred())

				victim := filepath.Join(baseDir, "victim")
				fetched, err := localSvc.GetAccountSource(accID, as.SourceID)
				Expect(err).ToNot(HaveOccurred())
				fetched.Config["directory"] = victim
				Expect(repo.UpdateAccountSource(fetched)).To(Succeed())
				Expect(os.MkdirAll(victim, 0750)).To(Succeed())
				Expect(os.WriteFile(filepath.Join(victim, "precious.json"), []byte("{}"), 0600)).To(Succeed())

				Expect(localSvc.DeleteAccountSource(accID, as.SourceID)).To(Succeed())

				// the victim directory is untouched
				_, err = os.Stat(filepath.Join(victim, "precious.json"))
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Describe("Drive interaction", func() {
			// No config juggling here: the suite bootstrap (sources_suite_test.go)
			// keeps drive.enabled=true for the whole suite. Overriding it in an
			// AfterEach would leak into subsequently running containers and break
			// specs that create Google Drive sources (Ginkgo randomizes the
			// container order per run).
			It("does not revoke the Drive connection when a local source is deleted", func() {
				// token files are written relative to the CWD; isolate them
				GinkgoT().Chdir(GinkgoT().TempDir())

				driveClient := OpenNewGoogleDriveConnection()
				driveSvc := NewAccountSourceService(repo, driveClient, localClient, NewSources())

				driveSource, err := driveSvc.CreateAccountSource(accID, models.GoogleDriveSource, "drive")
				Expect(err).ToNot(HaveOccurred())

				// simulate an existing Drive connection via its token file
				tokenFile := driveClient.tokenFileForAccount(accID)
				Expect(os.WriteFile(tokenFile, []byte("fake-token"), 0600)).To(Succeed())

				// delete a LOCAL source instead — Drive must not be touched
				localSource, err := driveSvc.CreateAccountSource(accID, models.LocalSource, "local")
				Expect(err).ToNot(HaveOccurred())
				Expect(driveSvc.DeleteAccountSource(accID, localSource.SourceID)).To(Succeed())

				_, err = os.Stat(tokenFile)
				Expect(err).ToNot(HaveOccurred()) // Drive token file still there

				// now delete the Drive source — its token file is removed
				Expect(driveSvc.DeleteAccountSource(accID, driveSource.SourceID)).To(Succeed())
				_, err = os.Stat(tokenFile)
				Expect(os.IsNotExist(err)).To(BeTrue())
			})
		})
	})
})
