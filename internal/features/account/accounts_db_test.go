// SPDX-License-Identifier: MIT

package account_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/db"
	"github.com/ottenwbe/recipes-manager/internal/features/account"
	"github.com/ottenwbe/recipes-manager/models"
	"github.com/sirupsen/logrus"
)

var _ = Describe("Account DB", func() {

	var (
		database      db.DB
		mongoDatabase account.AccountRepository
		err           error
	)

	BeforeEach(func() {
		addr := config.Config.GetString(db.RecipeDBHostCfg)
		database, err = db.NewDatabaseClient(addr)
		mongoDatabase = account.NewMongoAccountRepository(database, config.Config)
	})

	AfterEach(func() {
		_ = database.Close()
	})

	Context("client", func() {
		It("can be connected to w/o an error", func() {
			Expect(err).To(BeNil())
		})
	})

	Context("can save an account", func() {

		accountName := "test_create_account"
		issuer := "https://identity.example/realm/recipes"

		It("while not throwing an error", func() {
			acc, err := mongoDatabase.NewAccountWithIdentity(accountName, issuer, "subject-create-success", models.KEYCLOAK)

			Expect(err).To(BeNil())
			Expect(acc.Name).To(Equal(accountName))
			Expect(acc.OIDCIssuer).To(Equal(issuer))
		})

		It("rejects duplicate issuer and subject pairs", func() {
			subject := "subject-create-duplicate"
			_, err := mongoDatabase.NewAccountWithIdentity(accountName, issuer, subject, models.KEYCLOAK)
			Expect(err).To(BeNil())

			_, err = mongoDatabase.NewAccountWithIdentity(accountName, issuer, subject, models.KEYCLOAK)

			Expect(err).ToNot(BeNil())
		})

		It("allows the same email for different OIDC identities", func() {
			first, err := mongoDatabase.NewAccountWithIdentity(accountName, issuer, "subject-one", models.KEYCLOAK)
			Expect(err).To(BeNil())
			second, err := mongoDatabase.NewAccountWithIdentity(accountName, "https://other.example/realm", "subject-two", models.KEYCLOAK)
			Expect(err).To(BeNil())

			foundFirst, err := mongoDatabase.FindAccountByIdentity(first.OIDCIssuer, first.OIDCSubject)
			Expect(err).To(BeNil())
			foundSecond, err := mongoDatabase.FindAccountByIdentity(second.OIDCIssuer, second.OIDCSubject)
			Expect(err).To(BeNil())
			Expect(foundFirst.ID).To(Equal(first.ID))
			Expect(foundSecond.ID).To(Equal(second.ID))
			Expect(foundFirst.ID).ToNot(Equal(foundSecond.ID))
		})
	})

	Context("can find an account", func() {

		accountName := "test_find_acc"

		It("that has been stored beforehand", func() {
			a, _ := mongoDatabase.NewAccountWithIdentity(accountName, "https://identity.example/realm/recipes", "subject-find", models.KEYCLOAK)

			logrus.Info(json.Marshal(a))

			bAcc, err := mongoDatabase.FindAccountByIdentity(a.OIDCIssuer, a.OIDCSubject)

			Expect(err).To(BeNil())
			Expect(bAcc.Name).To(Equal(accountName))
			Expect(bAcc.ID).To(Equal(a.ID))
		})
	})

	Context("can delete", func() {

		accountName := "test_del_acc"

		It("a stored account by a ID", func() {
			idAccount, _ := mongoDatabase.NewAccount(accountName, models.KEYCLOAK)
			_ = mongoDatabase.DeleteAccountByID(idAccount.ID)
			foundAcc, err := mongoDatabase.FindAccount(accountName)

			Expect(err).ToNot(BeNil())
			Expect(foundAcc).To(BeNil())
		})

		It("a stored account by a name", func() {
			_, err = mongoDatabase.NewAccount(accountName, models.KEYCLOAK)
			_ = mongoDatabase.DeleteAccountByName(accountName)
			foundAcc, err := mongoDatabase.FindAccount(accountName)

			Expect(err).ToNot(BeNil())
			Expect(foundAcc).To(BeNil())
		})
	})
})
