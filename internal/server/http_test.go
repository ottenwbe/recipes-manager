// SPDX-License-Identifier: MIT

package server

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"io"
	"net/http"
	"net/http/httptest"
	"reflect"

	"github.com/ottenwbe/recipes-manager/internal/config"
)

var _ = Describe("http", func() {

	Context("creation of the http handler", func() {
		It("should be of type Handler", func() {
			r := NewHandler("*")
			Expect(reflect.TypeOf(r)).To(Equal(reflect.TypeOf(&ginHandler{})))
		})
	})

	Context("creation of the server", func() {
		It("should set the configured ADDRESS", func() {
			s := NewServerWithAddress(NewHandler("*"))
			Expect(s.Address).To(Equal(config.Config.GetString(AddressCfg)))
		})
	})

	Context("routes", func() {
		It("should create and cache a versioned api route", func() {
			r := NewHandler("*")
			v1 := r.API(1)
			Expect(v1).ToNot(BeNil())
			Expect(v1.Path()).To(Equal("/api/v1"))
			Expect(r.(*ginHandler).routerGroups).To(HaveKey("v1"))
		})
	})

	Context("request body limit", func() {
		It("should cap the request body at MaxRequestBodyBytes", func() {
			var bodyRead int
			handler := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				buf := make([]byte, 4096)
				for {
					n, err := r.Body.Read(buf)
					bodyRead += n
					if err != nil {
						break
					}
				}
			}))
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/recipes", nil)
			req.Body = io.NopCloser(&unlimitedReader{size: 10 * MaxRequestBodyBytes})
			handler.ServeHTTP(w, req)

			Expect(bodyRead).To(BeNumerically("<=", MaxRequestBodyBytes))
		})

		It("should allow bodies within the limit", func() {
			var bodyRead int
			handler := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				buf := make([]byte, 4096)
				for {
					n, err := r.Body.Read(buf)
					bodyRead += n
					if err != nil {
						break
					}
				}
			}))
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/recipes", nil)
			req.Body = io.NopCloser(&unlimitedReader{size: 100})
			handler.ServeHTTP(w, req)

			Expect(bodyRead).To(Equal(100))
		})
	})
})

// unlimitedReader produces size zero bytes without EOF until size is reached
type unlimitedReader struct {
	size int64
	read int64
}

func (r *unlimitedReader) Read(p []byte) (int, error) {
	if r.read >= r.size {
		return 0, io.EOF
	}
	n := int64(len(p))
	if remaining := r.size - r.read; remaining < n {
		n = remaining
	}
	r.read += n
	return int(n), nil
}
