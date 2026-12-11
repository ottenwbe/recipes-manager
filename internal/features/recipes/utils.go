/*
 * MIT License - see LICENSE file for details
 */

package recipes

// UniqueSlice removes duplicates and ensures that a slice only comprises unique elements
//
// WARNING: this compacts the slice in place, i.e., the input slice is modified
// (its elements are reordered/overwritten and the returned slice shares the
// input's backing array). Callers that must keep the input intact should copy
// it first. The order of first occurrence is preserved.
func UniqueSlice(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	last := 0
	for _, v := range input {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		input[last] = v
		last++
	}
	return input[:last]
}
