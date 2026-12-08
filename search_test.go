package bbtree

import (
	"math/rand"
	"slices"
	"testing"
)

// Every search routine must agree with a plain count, on full and partly
// filled nodes, for words that are present, absent and at either extreme.
func TestSearch(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 3000 {
		var a [slots]uint16
		n := r.Intn(slots + 1)
		spread := []int{1 << 16, 300, 4}[r.Intn(3)]
		for i := 0; i < n; i++ {
			a[i] = uint16(r.Intn(spread)) << uint(r.Intn(2)*8)
		}
		slices.Sort(a[:n])
		for i := n; i < slots; i++ {
			a[i] = 0xFFFF
		}
		var wide [slots]uint64
		for i, x := range a {
			wide[i] = uint64(x)<<40 | 0xABCDE
		}
		for range 100 {
			w := uint16(r.Intn(1 << 16))
			switch r.Intn(5) {
			case 0:
				w = a[r.Intn(slots)]
			case 1:
				w = 0
			case 2:
				w = 0xFFFF
			}
			want := 0
			for _, x := range a {
				if x < w {
					want++
				}
			}
			got := map[string]int{
				"search":       search(&a, w),
				"search16":     search16(&a, w),
				"searchRounds": searchRounds(&a, w),
				"wide":         search(&wide, uint64(w)<<40|0xABCDE),
			}
			for name, f := range searchVariants {
				got[name] = f(&a, w)
			}
			for name, g := range got {
				if g != want {
					t.Fatalf("%s(%v, %d) = %d, want %d", name, a[:n], w, g, want)
				}
			}
		}
	}
}
