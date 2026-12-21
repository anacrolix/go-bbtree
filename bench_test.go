package bbtree

import (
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

// BenchmarkQueue keeps n keys in a sliding window: each step appends a key
// and deletes the oldest.
func BenchmarkQueue(b *testing.B) {
	for _, n := range []int{1_000, 100_000, 1_000_000} {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			m := New[uint64, int]()
			for i := range n {
				m.Set(uint64(i), i)
			}
			for i := 0; b.Loop(); i++ {
				m.Set(uint64(n+i), i)
				m.Delete(uint64(i))
			}
		})
	}
}
