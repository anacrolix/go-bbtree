package bbtree

import (
	"cmp"
	"fmt"
	"math/rand"
	"testing"
)

func benchKeys(n int) []uint64 {
	r := rand.New(rand.NewSource(1))
	keys := make([]uint64, n)
	for i := range keys {
		keys[i] = r.Uint64()
	}
	return keys
}

func BenchmarkGet(b *testing.B) {
	for _, n := range []int{1_000, 100_000, 1_000_000} {
		keys := benchKeys(n)
		m := New[uint64, int]()
		for i, k := range keys {
			m.Set(k, i)
		}
		rand.New(rand.NewSource(2)).Shuffle(n, func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			for i := 0; b.Loop(); i++ {
				m.Get(keys[i%n])
			}
		})
	}
}

func BenchmarkSet(b *testing.B) {
	for _, n := range []int{1_000, 100_000, 1_000_000} {
		keys := benchKeys(n)
		b.Run(fmt.Sprintf("random/n=%d", n), func(b *testing.B) {
			var m *Map[uint64, int]
			for i := 0; b.Loop(); i++ {
				if i%n == 0 {
					m = New[uint64, int]()
				}
				m.Set(keys[i%n], i)
			}
		})
		b.Run(fmt.Sprintf("sorted/n=%d", n), func(b *testing.B) {
			var m *Map[uint64, int]
			for i := 0; b.Loop(); i++ {
				if i%n == 0 {
					m = New[uint64, int]()
				}
				m.Set(uint64(i%n), i)
			}
		})
	}
}

type funcKey struct{ a, b uint64 }

func compareFuncKey(x, y funcKey) int {
	if c := cmp.Compare(x.a, y.a); c != 0 {
		return c
	}
	return cmp.Compare(x.b, y.b)
}

// BenchmarkFunc is BenchmarkGet and BenchmarkSet for a map made by NewFunc,
// whose searches compare keys with the user's function only.
func BenchmarkFunc(b *testing.B) {
	for _, n := range []int{1_000, 100_000, 1_000_000} {
		r := rand.New(rand.NewSource(1))
		keys := make([]funcKey, n)
		for i := range keys {
			keys[i] = funcKey{r.Uint64() % 1024, r.Uint64()}
		}
		m := NewFunc[funcKey, int](compareFuncKey)
		for i, k := range keys {
			m.Set(k, i)
		}
		probes := append([]funcKey(nil), keys...)
		r.Shuffle(n, func(i, j int) { probes[i], probes[j] = probes[j], probes[i] })
		b.Run(fmt.Sprintf("Get/n=%d", n), func(b *testing.B) {
			for i := 0; b.Loop(); i++ {
				m.Get(probes[i%n])
			}
		})
		b.Run(fmt.Sprintf("Set/n=%d", n), func(b *testing.B) {
			var m *Map[funcKey, int]
			for i := 0; b.Loop(); i++ {
				if i%n == 0 {
					m = NewFunc[funcKey, int](compareFuncKey)
				}
				m.Set(keys[i%n], i)
			}
		})
	}
}
