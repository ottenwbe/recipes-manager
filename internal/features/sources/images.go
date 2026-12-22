// SPDX-License-Identifier: MIT

package sources

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	log "github.com/sirupsen/logrus"
)

const (
	metaData = "data:image/jpeg;base64,"
	// maxImageDownloadSize bounds image downloads (10 MiB) so a crafted
	// exported document cannot exhaust the server's memory.
	maxImageDownloadSize = 10 << 20
	// imageFetchTimeout bounds a single image download.
	imageFetchTimeout = 10 * time.Second
	// maxImageRedirects bounds redirect following for image downloads.
	maxImageRedirects = 5
)

// allowedImageContentTypes are the only content types accepted for downloaded
// images. SVG is deliberately excluded: it can carry active content.
var allowedImageContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

// blockedCIDRs covers special-purpose ranges not matched by the net.IP Is*
// helpers: CGNAT shared address space, benchmarking range and the deprecated
// site-local range.
var blockedCIDRs = func() []*net.IPNet {
	var out []*net.IPNet
	for _, cidr := range []string{"100.64.0.0/10", "198.18.0.0/15", "fec0::/10"} {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err) // constant, valid at init
		}
		out = append(out, network)
	}
	return out
}()

// isBlockedIP reports whether connections to ip must be refused (SSRF
// protection: loopback, private, link-local, unspecified, multicast and
// special-purpose ranges — including cloud metadata endpoints). It is a
// variable so specs can allow loopback for httptest servers.
var isBlockedIP = func(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.Equal(net.IPv4bcast) {
		return true
	}
	for _, network := range blockedCIDRs {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// validateImageURL checks that rawURL is an absolute http(s) URL with a host.
// IP-based restrictions are enforced at dial time (see safeDialContext).
func validateImageURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported image URL scheme %q", parsed.Scheme)
	}
	if parsed.Hostname() == "" {
		return nil, errors.New("image URL has no host")
	}
	return parsed, nil
}

// safeDialContext resolves the host and refuses to connect to blocked
// addresses. Dialing the already-validated IP directly also prevents
// DNS-rebinding TOCTOU between resolution and connection.
func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no addresses for host %q", host)
	}
	for _, ip := range ips {
		if isBlockedIP(ip.IP) {
			return nil, fmt.Errorf("refusing to connect to blocked address %s", ip.IP)
		}
	}
	// Any blocked address refuses the whole host (round-robin DNS must not
	// fall back to an internal address). Otherwise try each allowed address
	// so one unreachable IP does not fail an otherwise reachable host.
	dialer := net.Dialer{Timeout: 5 * time.Second}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// imageHTTPClient is used for all server-side image fetches. The scheme is
// validated per request (initial URL and every redirect); the resolved IPs
// are validated at dial time, which also covers redirect hops.
var imageHTTPClient = &http.Client{
	Timeout: imageFetchTimeout,
	Transport: &http.Transport{
		DialContext: safeDialContext,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		// via includes the initial request, so this allows exactly
		// maxImageRedirects redirect hops.
		if len(via) > maxImageRedirects {
			return fmt.Errorf("stopped after %d redirects", maxImageRedirects)
		}
		if _, err := validateImageURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	},
}

// DownloadIMGAsBase64 will download an image from an url. It returns a base64 encoded image.
//
// The URL originates from an exported document and must not be able to reach
// arbitrary endpoints: only http(s) URLs are fetched, connections to
// loopback/private/link-local addresses (incl. cloud metadata) are refused at
// dial time — also for redirect hops —, the response must be a 200 with an
// allowlisted image content type, and the body is size-limited.
func DownloadIMGAsBase64(rawURL string) (base64img string, err error) {
	if _, err := validateImageURL(rawURL); err != nil {
		return "", err
	}

	response, err := imageHTTPClient.Get(rawURL)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image download failed with status %s", response.Status)
	}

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

	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || !allowedImageContentTypes[mediaType] {
		return "", fmt.Errorf("unsupported image content type %q", response.Header.Get("Content-Type"))
	}

	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(buf), nil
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
