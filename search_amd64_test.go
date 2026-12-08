//go:build amd64 && !purego

package bbtree

var searchVariants = func() map[string]func(*[slots]uint16, uint16) int {
	m := map[string]func(*[slots]uint16, uint16) int{"sse2": countSSE2}
	if hasAVX2 {
		m["avx2"] = countAVX2
	}
	return m
}()
