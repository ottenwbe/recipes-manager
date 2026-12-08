/*
 * MIT License - see LICENSE file for details
 */

package sources_test

import (
	"testing"

	"github.com/ottenwbe/recipes-manager/internal/config"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestSources(t *testing.T) {
	RegisterFailHandler(Fail)
	// Google Drive sources require drive.enabled; enable it for these tests
	config.Config.SetDefault("drive.enabled", true)
	RunSpecs(t, "Sources Suite")
}
