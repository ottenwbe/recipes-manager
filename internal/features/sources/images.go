// SPDX-License-Identifier: MIT

package sources

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	metaData = "data:image/jpeg;base64,"
	// maxImageDownloadSize bounds image downloads (10 MiB) so a crafted
	// exported document cannot exhaust the server's memory.
	maxImageDownloadSize = 10 << 20
)

// DownloadIMGAsBase64 will download an image from an url. It returns a base64 encoded image.
//
// The URL originates from an exported document and must not be able to reach
// arbitrary endpoints: only http(s) URLs are fetched (no file://, data: or
// other schemes), and the response body is size-limited.
func DownloadIMGAsBase64(rawURL string) (base64img string, err error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("unsupported image URL scheme %q", parsed.Scheme)
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	response, err := client.Get(rawURL)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()

	// Read one byte more than the limit to detect oversized images instead
	// of silently truncating them.
	buf, err := io.ReadAll(io.LimitReader(response.Body, maxImageDownloadSize+1))
	if err != nil {
		log.WithError(err).WithField("url", rawURL).Error("Could not read response while downloading an image...")
		return "", err
	}
	if len(buf) > maxImageDownloadSize {
		return "", fmt.Errorf("image exceeds the maximum size of %d bytes", maxImageDownloadSize)
	}

	// Use the advertised image content type when present, so PNGs etc. get a
	// correct data URI; fall back to the jpeg default.
	prefix := metaData
	if contentType := response.Header.Get("Content-Type"); strings.HasPrefix(contentType, "image/") {
		prefix = "data:" + contentType + ";base64,"
	}

	// convert the buffered bytes to a base64 string
	return prefix + base64.StdEncoding.EncodeToString(buf), nil
}

// IMGFileToBase64 reads an image from a file at given path, i.e., /home/user/test.jpeg. This image is returned as base64 encoded string.
func IMGFileToBase64(path string) (string, error) {
	buf, err := os.ReadFile(path) // #nosec
	if err != nil {
		log.WithError(err).Error("Could not open image")
		return "", err
	}

	// convert the buffered bytes to a base64 string
	imgBase64Str := base64.StdEncoding.EncodeToString(buf)

	// add meta data
	base64img := metaData + imgBase64Str

	return base64img, nil
}
