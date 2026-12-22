// SPDX-License-Identifier: MIT

package sources

import (
	"net"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// allowLoopbackForTest stubs isBlockedIP so httptest servers (127.0.0.1) can
// be reached; the original blocker is restored afterwards.
func allowLoopbackForTest() {
	orig := isBlockedIP
	isBlockedIP = func(ip net.IP) bool { return false }
	GinkgoT().Cleanup(func() { isBlockedIP = orig })
}

var _ = Describe("DownloadIMGAsBase64", func() {

	It("rejects URLs with a non-http(s) scheme", func() {
		_, err := DownloadIMGAsBase64("file:///etc/passwd")
		Expect(err).To(HaveOccurred())
		_, err = DownloadIMGAsBase64("data:image/png;base64,AAAA")
		Expect(err).To(HaveOccurred())
		_, err = DownloadIMGAsBase64("ftp://example.com/img.jpg")
		Expect(err).To(HaveOccurred())
	})

	It("rejects relative URLs without a scheme", func() {
		_, err := DownloadIMGAsBase64("images/image1.jpg")
		Expect(err).To(HaveOccurred())
	})

	Context("SSRF protection", func() {

		It("blocks loopback, private, link-local and metadata addresses by default", func() {
			for _, u := range []string{
				"http://127.0.0.1:8080/img.jpg",
				"http://[::1]:8080/img.jpg",
				"http://10.0.0.1/img.jpg",
				"http://172.16.0.1/img.jpg",
				"http://192.168.1.1/img.jpg",
				"http://169.254.169.254/latest/meta-data/",
				"http://[fe80::1]/img.jpg",
				"http://0.0.0.0/img.jpg",
				// Special-purpose ranges not covered by the net.IP Is* helpers
				"http://100.64.0.1/img.jpg",      // CGNAT
				"http://198.18.0.1/img.jpg",      // benchmarking
				"http://[fec0::1]/img.jpg",       // deprecated site-local
				"http://255.255.255.255/img.jpg", // limited broadcast
				// IPv4-mapped IPv6 forms of blocked addresses
				"http://[::ffff:127.0.0.1]:8080/img.jpg",
				"http://[::ffff:169.254.169.254]/latest/meta-data/",
			} {
				_, err := DownloadIMGAsBase64(u)
				Expect(err).To(MatchError(ContainSubstring("blocked")), "expected %s to be blocked", u)
			}
		})

		It("treats the default blocker correctly for public and private IPs", func() {
			Expect(isBlockedIP(net.ParseIP("8.8.8.8"))).To(BeFalse())
			Expect(isBlockedIP(net.ParseIP("1.1.1.1"))).To(BeFalse())
			Expect(isBlockedIP(net.ParseIP("127.0.0.1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("10.1.2.3"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("172.16.5.4"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("192.168.0.10"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("169.254.169.254"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("fe80::1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("fd00::1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("::1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("0.0.0.0"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("100.64.0.1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("198.18.0.1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("fec0::1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("255.255.255.255"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("::ffff:127.0.0.1"))).To(BeTrue())
			Expect(isBlockedIP(net.ParseIP("::ffff:8.8.8.8"))).To(BeFalse())
		})

		It("refuses redirect hops to blocked addresses", func() {
			// Single stub: allow everything except one loopback alias used as
			// the redirect target (httptest itself listens on 127.0.0.1).
			orig := isBlockedIP
			isBlockedIP = func(ip net.IP) bool { return ip.String() == "127.0.0.99" }
			GinkgoT().Cleanup(func() { isBlockedIP = orig })

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://127.0.0.99:9/img.jpg", http.StatusFound)
			}))
			GinkgoT().Cleanup(server.Close)

			_, err := DownloadIMGAsBase64(server.URL + "/img.jpg")
			Expect(err).To(MatchError(ContainSubstring("blocked")))
		})

		It("stops after the redirect limit", func() {
			allowLoopbackForTest()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
			}))
			GinkgoT().Cleanup(server.Close)

			_, err := DownloadIMGAsBase64(server.URL + "/img.jpg")
			Expect(err).To(MatchError(ContainSubstring("redirects")))
		})

		It("refuses redirect hops to non-http(s) schemes", func() {
			allowLoopbackForTest()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
			}))
			GinkgoT().Cleanup(server.Close)

			_, err := DownloadIMGAsBase64(server.URL + "/img.jpg")
			Expect(err).To(MatchError(ContainSubstring("scheme")))
		})
	})

	Context("response validation", func() {

		It("downloads a small image and prefixes the advertised content type", func() {
			allowLoopbackForTest()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write([]byte("fakepng"))
			}))
			GinkgoT().Cleanup(server.Close)

			img, err := DownloadIMGAsBase64(server.URL + "/img.png")
			Expect(err).ToNot(HaveOccurred())
			Expect(img).To(HavePrefix("data:image/png;base64,"))
		})

		It("rejects non-200 responses", func() {
			allowLoopbackForTest()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "image/png")
				w.WriteHeader(http.StatusNotFound)
			}))
			GinkgoT().Cleanup(server.Close)

			_, err := DownloadIMGAsBase64(server.URL + "/img.png")
			Expect(err).To(MatchError(ContainSubstring("404")))
		})

		It("rejects responses without an allowlisted image content type", func() {
			allowLoopbackForTest()
			for _, ct := range []string{"", "text/html", "image/svg+xml", "application/json"} {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if ct != "" {
						w.Header().Set("Content-Type", ct)
					}
					_, _ = w.Write([]byte("data"))
				}))
				_, err := DownloadIMGAsBase64(server.URL + "/img")
				Expect(err).To(MatchError(ContainSubstring("content type")), "content type %q should be rejected", ct)
				server.Close()
			}
		})

		It("rejects images larger than the limit instead of truncating them", func() {
			allowLoopbackForTest()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(make([]byte, maxImageDownloadSize+1))
			}))
			GinkgoT().Cleanup(server.Close)

			_, err := DownloadIMGAsBase64(server.URL + "/big.png")
			Expect(err).To(MatchError(ContainSubstring("maximum size")))
		})
	})
})
