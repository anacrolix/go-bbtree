//go:build !amd64 || purego

package bbtree

// search16 is search for two-byte inline keys.
func search16(a *[slots]uint16, w uint16) int {
	return searchRounds(a, w)
}
