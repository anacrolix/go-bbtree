package bench

import (
	"cmp"
	"fmt"
	"math/rand"
	"testing"

	ajbtree "github.com/anacrolix/btree"
	"github.com/anacrolix/go-bbtree"
	googlebtree "github.com/google/btree"
	tidwallbtree "github.com/tidwall/btree"
	"github.com/tidwall/btype"
)

// impl is one ordered map under test, through the calls the workloads make.
type impl[K any] struct {
	name string
	new  func() ops[K]
}

type ops[K any] struct {
	set    func(K, int)
	get    func(K) (int, bool)
	delete func(K)
	scan   func() int
}

func impls[K cmp.Ordered]() []impl[K] {
	return []impl[K]{
		{"bbtree", func() ops[K] {
			m := bbtree.New[K, int]()
			return ops[K]{
				set:    func(k K, v int) { m.Set(k, v) },
				get:    m.Get,
				delete: func(k K) { m.Delete(k) },
				scan: func() (n int) {
					for range m.All() {
						n++
					}
					return n
				},
			}
		}},
		{"btype", func() ops[K] {
			m := btype.NewMap[K, int]()
			return ops[K]{
				set:    func(k K, v int) { m.Set(k, v) },
				get:    m.Get,
				delete: func(k K) { m.Delete(k) },
				scan: func() (n int) {
					for range m.All() {
						n++
					}
					return n
				},
			}
		}},
		{"tidwall", func() ops[K] {
			m := new(tidwallbtree.Map[K, int])
			return ops[K]{
				set:    func(k K, v int) { m.Set(k, v) },
				get:    m.Get,
				delete: func(k K) { m.Delete(k) },
				scan: func() (n int) {
					m.Scan(func(K, int) bool { n++; return true })
					return n
				},
			}
		}},
		{"anacrolix", func() ops[K] {
			m := ajbtree.MakeMap[K, int](cmp.Compare[K])
			return ops[K]{
				set:    func(k K, v int) { m.Upsert(k, v) },
				get:    m.Get,
				delete: func(k K) { m.Delete(k) },
				scan: func() (n int) {
					it := m.Iterator()
					for it.First(); it.Valid(); it.Next() {
						n++
					}
					return n
				},
			}
		}},
		{"google", func() ops[K] {
			type item struct {
				k K
				v int
			}
			m := googlebtree.NewG(32, func(a, b item) bool { return a.k < b.k })
			return ops[K]{
				set: func(k K, v int) { m.ReplaceOrInsert(item{k, v}) },
				get: func(k K) (int, bool) {
					it, ok := m.Get(item{k: k})
					return it.v, ok
				},
				delete: func(k K) { m.Delete(item{k: k}) },
				scan: func() (n int) {
					m.Ascend(func(item) bool { n++; return true })
					return n
				},
			}
		}},
	}
}

var sizes = []int{1_000, 100_000, 1_000_000}

func run[K cmp.Ordered](b *testing.B, kind string, keysFor func(n int) (random, sorted []K)) {
	runImpls(b, kind, sizes, impls[K](), keysFor)
}

func runImpls[K cmp.Ordered](b *testing.B, kind string, sizes []int, impls []impl[K], keysFor func(n int) (random, sorted []K)) {
	for _, n := range sizes {
		random, sorted := keysFor(n)
		// Lookups in an order of their own, so that a get does not follow
		// the insert of the same key.
		probes := append([]K(nil), random...)
		rand.New(rand.NewSource(2)).Shuffle(len(probes), func(i, j int) { probes[i], probes[j] = probes[j], probes[i] })
		for _, im := range impls {
			name := func(op string) string { return fmt.Sprintf("%s/%s/n=%d/%s", kind, op, n, im.name) }
			full := im.new()
			for i, k := range random {
				full.set(k, i)
			}
			b.Run(name("Get"), func(b *testing.B) {
				for i := 0; b.Loop(); i++ {
					full.get(probes[i%n])
				}
			})
			b.Run(name("InsertRandom"), func(b *testing.B) {
				b.ReportAllocs()
				var m ops[K]
				for i := 0; b.Loop(); i++ {
					if i%n == 0 {
						m = im.new()
					}
					m.set(random[i%n], i)
				}
			})
			b.Run(name("InsertSorted"), func(b *testing.B) {
				var m ops[K]
				for i := 0; b.Loop(); i++ {
					if i%n == 0 {
						m = im.new()
					}
					m.set(sorted[i%n], i)
				}
			})
			b.Run(name("DeleteInsert"), func(b *testing.B) {
				// Steady state: remove a random key and put it back.
				for i := 0; b.Loop(); i++ {
					k := probes[i%n]
					full.delete(k)
					full.set(k, i)
				}
			})
			b.Run(name("Scan"), func(b *testing.B) {
				for b.Loop() {
					if full.scan() != n {
						b.Fatal("short scan")
					}
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/entry")
			})
		}
	}
}

func BenchmarkUint64(b *testing.B) {
	run(b, "u64", func(n int) (random, sorted []uint64) {
		r := rand.New(rand.NewSource(1))
		seen := make(map[uint64]bool, n)
		for len(random) < n {
			if k := r.Uint64(); !seen[k] {
				seen[k] = true
				random = append(random, k)
			}
		}
		sorted = make([]uint64, n)
		for i := range sorted {
			sorted[i] = uint64(i)
		}
		return random, sorted
	})
}

func BenchmarkDense(b *testing.B) {
	run(b, "dense", func(n int) (random, sorted []int) {
		random = rand.New(rand.NewSource(1)).Perm(n)
		sorted = make([]int, n)
		for i := range sorted {
			sorted[i] = i
		}
		return random, sorted
	})
}

func BenchmarkString(b *testing.B) {
	run(b, "string", func(n int) (random, sorted []string) {
		sorted = make([]string, n)
		for i := range sorted {
			sorted[i] = fmt.Sprintf("/home/user/project/src/file-%08d.go", i)
		}
		random = append([]string(nil), sorted...)
		rand.New(rand.NewSource(1)).Shuffle(n, func(i, j int) { random[i], random[j] = random[j], random[i] })
		return random, sorted
	})
}
