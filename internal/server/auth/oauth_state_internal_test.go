// SPDX-License-Identifier: MIT

package auth

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("OAuth state expiry and capacity", func() {

	var sm *StateMap

	BeforeEach(func() {
		sm = &StateMap{m: make(map[string]*State)}
	})

	It("expires states older than StateTTL", func() {
		state := sm.CreateState("http://localhost:3000", false)
		sm.m[state.StateString].createdAt = time.Now().Add(-2 * StateTTL)

		found, ok := sm.Get(state.StateString)
		Expect(ok).To(BeFalse())
		Expect(found).To(BeNil())
		Expect(sm.FindAndDelete(state.StateString)).To(BeNil())
	})

	It("keeps fresh states valid", func() {
		state := sm.CreateState("http://localhost:3000", true)

		found, ok := sm.Get(state.StateString)
		Expect(ok).To(BeTrue())
		Expect(found.Signup).To(BeTrue())
	})

	It("purges expired states when the cache grows beyond MaxStates", func() {
		// fill the map with MaxStates-1 fresh states
		for i := 0; i < MaxStates-1; i++ {
			sm.CreateState("http://localhost:3000", false)
		}
		// add one state that is already expired -> map is at the cap
		expired := sm.CreateState("http://old", false)
		sm.m[expired.StateString].createdAt = time.Now().Add(-2 * StateTTL)
		Expect(sm.m).To(HaveLen(MaxStates))

		// the next insert purges the expired state and stays at the cap
		sm.CreateState("http://localhost:3000", false)
		Expect(sm.m).To(HaveLen(MaxStates))
		_, ok := sm.m[expired.StateString]
		Expect(ok).To(BeFalse())
	})
})
