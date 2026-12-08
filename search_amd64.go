//go:build amd64 && !purego

package bbtree

// hasAVX2 reports whether the CPU and the operating system support AVX2.
var hasAVX2 = detectAVX2()

func cpuid(eax, ecx uint32) (a, b, c, d uint32)
func xgetbv() (eax, edx uint32)

func detectAVX2() bool {
	maxID, _, _, _ := cpuid(0, 0)
	if maxID < 7 {
		return false
	}
	_, _, c1, _ := cpuid(1, 0)
	const osxsave, avx = 1 << 27, 1 << 28
	if c1&(osxsave|avx) != osxsave|avx {
		return false
	}
	// The operating system must save the upper halves of the YMM registers.
	if xcr0, _ := xgetbv(); xcr0&6 != 6 {
		return false
	}
	_, b7, _, _ := cpuid(7, 0)
	return b7&(1<<5) != 0
}

func countAVX2(a *[slots]uint16, w uint16) int
func countSSE2(a *[slots]uint16, w uint16) int

// search16 is search for two-byte inline keys.
func search16(a *[slots]uint16, w uint16) int {
	if hasAVX2 {
		return countAVX2(a, w)
	}
	return countSSE2(a, w)
}
