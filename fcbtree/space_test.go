package fcbtree

import (
	"math/rand"
	"testing"
	"unsafe"
)

// TestSpace reports what front coding and short separators save for each
// of the benchmark key sets, inserted in random order.
func TestSpace(t *testing.T) {
	for name, gen := range benchKeys {
		keys := gen()
		rand.New(rand.NewSource(5)).Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		var tr Tree[struct{}]
		whole := 0
		for _, k := range keys {
			if _, replaced := tr.Set(k, struct{}{}); !replaced {
				whole += len(k)
			}
		}
		var leaves, leafBytes, inners, seps, sepBytes int
		var walk func(p unsafe.Pointer, h int)
		walk = func(p unsafe.Pointer, h int) {
			b := (*block)(p)
			if h == 0 {
				leaves++
				leafBytes += len(b.data)
				return
			}
			inners++
			seps += b.n
			sepBytes += len(b.data)
			for i := 0; i <= b.n; i++ {
				walk((*inner)(p).kids[i], h-1)
			}
		}
		walk(tr.root, tr.height)
		n := float64(tr.Len())
		t.Logf("%-9s %5.1f bytes a key whole, %5.1f stored in leaves (plus 6 of index); %4.1f a separator in %d inner nodes; leaves %.0f%% full",
			name, float64(whole)/n, float64(leafBytes)/n, float64(sepBytes)/float64(seps), inners, 100*n/float64(leaves*maxKeys))
	}
}
