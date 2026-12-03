/*
 * MIT License - see LICENSE file for details
 */

package sources

import (
	"fmt"
	"net/url"

	"github.com/ottenwbe/recipes-manager/internal/config"
	log "github.com/sirupsen/logrus"
)

// CBytes takes a byte string and casts it to a comma separated string representation of that byte string
func CBytes(bytes []byte) string {
	var (
		result   = "["
		numBytes = len(bytes)
	)
	for i := 0; i < numBytes-1; i++ {
		result += fmt.Sprintf("%v", int(bytes[i])) + ","
	}
	result += fmt.Sprintf("%v", int(bytes[numBytes-1]))
	return result + "]"
}

const (
	// SOURCEREDIRECT represents the host address configuration name
	SOURCEREDIRECT = "source.redirect"
	// REDIRECT represents a query parameter that can be set to change source.redirect
	REDIRECT = "redirect"
)

func init() {
	config.Config.SetDefault(SOURCEREDIRECT, "http://localhost:8080/#!/src")
}

// extractSourceRedirectOrDefault returns the redirect query parameter if
// present, otherwise the configured source.redirect default.
// Callers must validate the result (e.g. auth.ValidateReturnURL) before
// redirecting to it — never redirect to a raw client-supplied URL.
func extractSourceRedirectOrDefault(query url.Values) string {
	if len(query[REDIRECT]) > 0 {
		log.Debugf("Got Redirect to %v", query[REDIRECT][0])
		return query[REDIRECT][0]
	}
	return config.Config.GetString(SOURCEREDIRECT)
}
