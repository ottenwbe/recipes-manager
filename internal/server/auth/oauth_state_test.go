// SPDX-License-Identifier: MIT

package auth_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/ottenwbe/recipes-manager/internal/server/auth"
)

var _ = Describe("OAuth State", func() {

	Context("State", func() {
		It("can be stored and be found", func() {
			state := auth.States.CreateState("test-url", true)
			result, ok := auth.States.Get(state.StateString)
			Expect(ok).To(BeTrue())
			Expect(result).To(Equal(state))
		})

		It("can be found and deleted", func() {
			state := auth.States.CreateState("test-url", true)

			result := auth.States.FindAndDelete(state.StateString)
			_, ok := auth.States.Get(state.StateString)

			Expect(result).ToNot(BeNil())
			Expect(ok).To(BeFalse())
		})
	})

})
