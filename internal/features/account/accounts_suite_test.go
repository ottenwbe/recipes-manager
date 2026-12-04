// SPDX-License-Identifier: MIT

package account_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/ottenwbe/recipes-manager/internal/config"
	"github.com/ottenwbe/recipes-manager/internal/server"
)

// TestAccounts suite
func TestAccounts(t *testing.T) {
	RegisterFailHandler(Fail)
	// Use a dedicated port so the suite does not collide with a server on the
	// default :8080 (e.g. a local minikube ingress port-forward): the test
	// server would fail to bind and the status poll would hit that other server.
	config.Config.SetDefault(server.AddressCfg, "127.0.0.1:18080")
	RunSpecs(t, "Accounts Suite")
}
