// SPDX-License-Identifier: MIT

package sources

import (
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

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

	It("downloads a small image and prefixes the advertised content type", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("fakepng"))
		}))
		GinkgoT().Cleanup(server.Close)

		img, err := DownloadIMGAsBase64(server.URL + "/img.png")
		Expect(err).ToNot(HaveOccurred())
		Expect(img).To(HavePrefix("data:image/png;base64,"))
	})

	It("falls back to the jpeg data URI when no image content type is sent", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("fakejpg"))
		}))
		GinkgoT().Cleanup(server.Close)

		img, err := DownloadIMGAsBase64(server.URL + "/img.jpg")
		Expect(err).ToNot(HaveOccurred())
		Expect(img).To(HavePrefix("data:image/jpeg;base64,"))
	})

	It("rejects images larger than the limit instead of truncating them", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(make([]byte, maxImageDownloadSize+1))
		}))
		GinkgoT().Cleanup(server.Close)

		_, err := DownloadIMGAsBase64(server.URL + "/big.jpg")
		Expect(err).To(MatchError(ContainSubstring("maximum size")))
	})
})
