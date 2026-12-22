// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/models"
	"golang.org/x/oauth2"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// driveTestServer serves fake Drive API responses (files.list, files.get and
// files.export) so the Drive client can be tested without Google.
type driveTestServer struct {
	rootPages    []*drive.FileList      // pages of the root listing (folder search)
	recipePages  []*drive.FileList      // pages of the recipes folder content
	filesByID    map[string]*drive.File // files.get by ID
	exportBody   string
	exportCode   int
	listStatus   int // non-zero: fail files.list with this status
	listRequests int
	getRequests  int
}

// nameFromQuery extracts the name = '...' literal from a Drive query string.
var nameFromQuery = regexp.MustCompile(`name = '((?:[^'\\]|\\.)*)'`)

func queryName(q string) string {
	m := nameFromQuery.FindStringSubmatch(q)
	if m == nil {
		return ""
	}
	return strings.ReplaceAll(m[1], `\'`, "'")
}

// filterFolderPages emulates the server-side folder query (mimeType folder,
// not trashed, name match) page by page, preserving page tokens.
func filterFolderPages(pages []*drive.FileList, name string) []*drive.FileList {
	out := make([]*drive.FileList, len(pages))
	for i, p := range pages {
		filtered := &drive.FileList{NextPageToken: p.NextPageToken}
		for _, f := range p.Files {
			if f.MimeType == driveFolderMimeType && !f.Trashed && (name == "" || f.Name == name) {
				filtered.Files = append(filtered.Files, f)
			}
		}
		out[i] = filtered
	}
	return out
}

func (ts *driveTestServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/export") {
			code := ts.exportCode
			if code == 0 {
				code = http.StatusOK
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(ts.exportBody))
			return
		}

		// files.get: .../files/{id}
		if strings.Contains(r.URL.Path, "/files/") {
			ts.getRequests++
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/files/")+len("/files/"):]
			if f, ok := ts.filesByID[id]; ok {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(f)
				return
			}
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}

		// files.list
		ts.listRequests++
		if ts.listStatus != 0 {
			http.Error(w, "list failed", ts.listStatus)
			return
		}

		query := r.URL.Query()
		q := query.Get("q")
		pages := ts.rootPages
		if strings.Contains(q, "in parents") {
			pages = ts.recipePages
		} else {
			pages = filterFolderPages(ts.rootPages, queryName(q))
		}

		// The first page is requested without a pageToken; subsequent pages
		// carry the NextPageToken of the page before them.
		page := selectPage(pages, query.Get("pageToken"))
		if page == nil {
			http.Error(w, "unknown page token", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	})
}

// selectPage returns the page requested via its token: the first page for an
// empty token, otherwise the page following the one whose NextPageToken was
// sent by the client.
func selectPage(pages []*drive.FileList, wantToken string) *drive.FileList {
	if wantToken == "" {
		if len(pages) > 0 {
			return pages[0]
		}
		return nil
	}
	for i, p := range pages {
		if p.NextPageToken == wantToken && i+1 < len(pages) {
			return pages[i+1]
		}
	}
	return nil
}

// newTestDriveService returns a drive.Service talking to the given handler
// instead of Google.
func newTestDriveService(handler http.Handler) *drive.Service {
	server := httptest.NewServer(handler)
	GinkgoT().Cleanup(server.Close)
	srv, err := drive.NewService(context.Background(),
		option.WithHTTPClient(server.Client()),
		option.WithEndpoint(server.URL))
	Expect(err).ToNot(HaveOccurred())
	return srv
}

var _ = Describe("DriveClient", func() {
	Context("OpenNewGoogleDriveConnection", func() {

		var (
			client = OpenNewGoogleDriveConnection()
		)

		It("should create a valid DriveClient", func() {
			Expect(client).ToNot(BeNil())
		})

	})

	Context("getRecipesList", func() {
		// Use the configured folder name in the fixtures instead of mutating
		// the global config, so no spec state can leak (AGENTS.md rules).
		folderName := config.Config.GetString(DriveRecipesFolderNameCfg)
		otherName := folderName + " (other)"

		Context("pagination", func() {
			It("aggregates recipes across all pages of the folder", func() {
				ts := &driveTestServer{
					rootPages: []*drive.FileList{
						{Files: []*drive.File{{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType}}},
					},
					recipePages: []*drive.FileList{
						{
							Files:         []*drive.File{{Id: "recipe-1", Name: "One"}, {Id: "recipe-2", Name: "Two"}},
							NextPageToken: "page-2",
						},
						{
							Files: []*drive.File{{Id: "recipe-3", Name: "Three"}, {Id: "recipe-4", Name: "Four"}},
						},
					},
				}

				list, err := getRecipesList(newTestDriveService(ts.handler()), "")
				Expect(err).ToNot(HaveOccurred())
				Expect(list.Files).To(HaveLen(4))
				Expect(list.Files[0].Id).To(Equal("recipe-1"))
				Expect(list.Files[3].Id).To(Equal("recipe-4"))
			})

			It("finds the recipes folder on a later page of the root listing", func() {
				ts := &driveTestServer{
					rootPages: []*drive.FileList{
						{
							Files:         []*drive.File{{Id: "other-1", Name: otherName}},
							NextPageToken: "page-2",
						},
						{Files: []*drive.File{{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType}}},
					},
					recipePages: []*drive.FileList{
						{Files: []*drive.File{{Id: "recipe-1", Name: "One"}}},
					},
				}

				list, err := getRecipesList(newTestDriveService(ts.handler()), "")
				Expect(err).ToNot(HaveOccurred())
				Expect(list.Files).To(HaveLen(1))
			})

			It("returns an error when the recipes folder does not exist", func() {
				ts := &driveTestServer{
					rootPages: []*drive.FileList{
						{Files: []*drive.File{{Id: "other-1", Name: otherName}}},
					},
				}

				_, err := getRecipesList(newTestDriveService(ts.handler()), "")
				Expect(err).To(MatchError(ContainSubstring(folderName)))
			})
		})
	})

	Context("folder resolution", func() {
		folderName := config.Config.GetString(DriveRecipesFolderNameCfg)

		It("resolves a persisted folder ID directly without a name search", func() {
			ts := &driveTestServer{
				filesByID: map[string]*drive.File{
					"folder-1": {Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType},
				},
				recipePages: []*drive.FileList{
					{Files: []*drive.File{{Id: "recipe-1", Name: "One"}}},
				},
			}

			list, err := getRecipesList(newTestDriveService(ts.handler()), "folder-1")
			Expect(err).ToNot(HaveOccurred())
			Expect(list.Files).To(HaveLen(1))
			Expect(ts.getRequests).To(Equal(1))  // files.get for verification
			Expect(ts.listRequests).To(Equal(1)) // only the folder-content list, no root search
		})

		It("rejects a persisted folder ID that is not a folder", func() {
			ts := &driveTestServer{
				filesByID: map[string]*drive.File{
					"file-1": {Id: "file-1", Name: "doc", MimeType: "text/html"},
				},
			}
			_, err := resolveRecipesFolderID(newTestDriveService(ts.handler()), "file-1")
			Expect(err).To(MatchError(ContainSubstring("not a folder")))
		})

		It("rejects a persisted folder ID that is trashed or missing", func() {
			ts := &driveTestServer{
				filesByID: map[string]*drive.File{
					"folder-trashed": {Id: "folder-trashed", Name: folderName, MimeType: driveFolderMimeType, Trashed: true},
				},
			}
			srv := newTestDriveService(ts.handler())
			_, err := resolveRecipesFolderID(srv, "folder-trashed")
			Expect(err).To(MatchError(ContainSubstring("trashed")))
			_, err = resolveRecipesFolderID(srv, "missing")
			Expect(err).To(MatchError(ContainSubstring("not accessible")))
		})

		It("ignores same-named non-folder files in the name search", func() {
			ts := &driveTestServer{
				rootPages: []*drive.FileList{
					{Files: []*drive.File{{Id: "file-1", Name: folderName, MimeType: "text/html"}}},
				},
			}
			_, err := findRecipesFolderByName(newTestDriveService(ts.handler()))
			Expect(err).To(MatchError(ContainSubstring("not found")))
		})

		It("fails the name search when the folder name is ambiguous", func() {
			ts := &driveTestServer{
				rootPages: []*drive.FileList{
					{Files: []*drive.File{
						{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType},
						{Id: "folder-2", Name: folderName, MimeType: driveFolderMimeType},
					}},
				},
			}
			_, err := findRecipesFolderByName(newTestDriveService(ts.handler()))
			Expect(err).To(MatchError(ContainSubstring("ambiguous")))
		})

		It("resolves the folder ID via the client for a connected account", func() {
			ts := &driveTestServer{
				rootPages: []*drive.FileList{
					{Files: []*drive.File{{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType}}},
				},
			}
			client := OpenNewGoogleDriveConnection()
			accID := models.AccID(uuid.New())
			client.accountRecipes[accID] = newDriveRecipes(newTestDriveService(ts.handler()), "")

			id, err := client.ResolveRecipesFolderForAccount(accID)
			Expect(err).ToNot(HaveOccurred())
			Expect(id).To(Equal("folder-1"))
		})
	})

	Context("driveRecipes cache", func() {
		folderName := config.Config.GetString(DriveRecipesFolderNameCfg)

		It("retries a failed cache initialization instead of poisoning the cache", func() {
			ts := &driveTestServer{listStatus: http.StatusInternalServerError}
			r := newDriveRecipes(newTestDriveService(ts.handler()), "")

			Expect(r.List()).To(BeEmpty())
			Expect(ts.listRequests).To(Equal(1))

			// Within the cooldown the failure is not retried on every call
			r.List()
			r.Num()
			Expect(ts.listRequests).To(Equal(1))

			// Once the cooldown has passed, the next call retries
			r.lastFailedAt = time.Now().Add(-driveCacheRetryCooldown - time.Second)
			r.List()
			Expect(ts.listRequests).To(Equal(2))
		})

		It("caches a successful listing and does not re-fetch", func() {
			// A minimal document the parser accepts: a title, the configured
			// instructions heading (which moves the parser into the
			// description state required at EOF) and some steps.
			instructionTitle := config.Config.GetString(DriveRecipeInstructionsTitle)
			ts := &driveTestServer{
				rootPages:   []*drive.FileList{{Files: []*drive.File{{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType}}}},
				recipePages: []*drive.FileList{{Files: []*drive.File{{Id: "recipe-1", Name: "One"}}}},
				exportBody:  "<html><body><p>My Recipe</p><h1>" + instructionTitle + "</h1><p>Steps</p></html>",
			}
			r := newDriveRecipes(newTestDriveService(ts.handler()), "")

			Expect(r.List()).To(HaveLen(1))
			Expect(r.Pictures(r.List()[0].ID)).To(BeNil())
			Expect(ts.listRequests).To(Equal(2)) // root page + folder content

			// Further reads are served from the cache
			Expect(r.List()).To(HaveLen(1))
			Expect(ts.listRequests).To(Equal(2))
		})

		It("loads the cache exactly once under concurrent reads", func() {
			instructionTitle := config.Config.GetString(DriveRecipeInstructionsTitle)
			ts := &driveTestServer{
				rootPages:   []*drive.FileList{{Files: []*drive.File{{Id: "folder-1", Name: folderName, MimeType: driveFolderMimeType}}}},
				recipePages: []*drive.FileList{{Files: []*drive.File{{Id: "recipe-1", Name: "One"}}}},
				exportBody:  "<html><body><p>My Recipe</p><h1>" + instructionTitle + "</h1><p>Steps</p></html>",
			}
			r := newDriveRecipes(newTestDriveService(ts.handler()), "")

			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = r.List()
				}()
			}
			wg.Wait()

			Expect(r.List()).To(HaveLen(1))
			Expect(ts.listRequests).To(Equal(2)) // one load only: root page + folder content
		})
	})

	Context("token storage", func() {
		It("stores token files in the configured directory", func() {
			dir := GinkgoT().TempDir()
			config.Config.SetDefault(TokenEncryptionKeyCfg, "test-key")
			config.Config.SetDefault(DriveTokenDirectoryCfg, dir)
			DeferCleanup(func() {
				config.Config.SetDefault(TokenEncryptionKeyCfg, "")
				config.Config.SetDefault(DriveTokenDirectoryCfg, "")
			})

			client := OpenNewGoogleDriveConnection()
			accountID := models.AccID(uuid.New())

			file := client.tokenFileForAccount(accountID)
			Expect(filepath.Dir(file)).To(Equal(dir))

			Expect(client.saveTokenForAccount(accountID, &oauth2.Token{AccessToken: "tok"})).To(Succeed())

			entries, err := os.ReadDir(dir)
			Expect(err).ToNot(HaveOccurred())
			Expect(entries).To(HaveLen(1))

			tok, err := client.tokenFromFileForAccount(accountID)
			Expect(err).ToNot(HaveOccurred())
			Expect(tok.AccessToken).To(Equal("tok"))
		})
	})

	Context("boundedTokenSource", func() {
		newConfig := func(tokenURL string) *oauth2.Config {
			return &oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: tokenURL}}
		}

		It("returns a valid token without refreshing", func() {
			valid := &oauth2.Token{AccessToken: "valid", Expiry: time.Now().Add(time.Hour)}
			src := &boundedTokenSource{config: newConfig("http://127.0.0.1:1/token"), token: valid}

			tok, err := src.Token()
			Expect(err).ToNot(HaveOccurred())
			Expect(tok.AccessToken).To(Equal("valid"))
		})

		It("refreshes an expired token once and reuses it", func() {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"new-access","token_type":"Bearer","expires_in":3600}`))
			}))
			GinkgoT().Cleanup(server.Close)

			expired := &oauth2.Token{AccessToken: "old", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Hour)}
			src := &boundedTokenSource{config: newConfig(server.URL), token: expired}

			tok, err := src.Token()
			Expect(err).ToNot(HaveOccurred())
			Expect(tok.AccessToken).To(Equal("new-access"))

			// The refreshed token is cached: no second refresh.
			tok, err = src.Token()
			Expect(err).ToNot(HaveOccurred())
			Expect(tok.AccessToken).To(Equal("new-access"))
			Expect(requests).To(Equal(1))
		})

		It("returns refresh errors", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "nope", http.StatusInternalServerError)
			}))
			GinkgoT().Cleanup(server.Close)

			expired := &oauth2.Token{AccessToken: "old", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Hour)}
			src := &boundedTokenSource{config: newConfig(server.URL), token: expired}

			_, err := src.Token()
			Expect(err).To(HaveOccurred())
		})
	})

	Context("downloadHTML", func() {
		It("returns an error instead of panicking when the export fails", func() {
			ts := &driveTestServer{exportCode: http.StatusInternalServerError}

			reader, err := downloadHTML(newTestDriveService(ts.handler()), "broken-file")
			Expect(err).To(HaveOccurred())
			Expect(reader).To(BeNil())
		})

		It("returns the exported html body", func() {
			ts := &driveTestServer{exportCode: http.StatusOK, exportBody: "<html><body>Recipe</body></html>"}

			reader, err := downloadHTML(newTestDriveService(ts.handler()), "file-1")
			Expect(err).ToNot(HaveOccurred())
			Expect(reader).ToNot(BeNil())
			content, readErr := io.ReadAll(reader)
			Expect(readErr).ToNot(HaveOccurred())
			Expect(string(content)).To(Equal("<html><body>Recipe</body></html>"))
		})

		It("rejects documents larger than the size cap instead of truncating them", func() {
			ts := &driveTestServer{
				exportCode: http.StatusOK,
				exportBody: strings.Repeat("a", maxRecipeDocumentSize+1),
			}

			reader, err := downloadHTML(newTestDriveService(ts.handler()), "huge-file")
			Expect(err).To(MatchError(ContainSubstring("maximum size")))
			Expect(reader).To(BeNil())
		})
	})
})
