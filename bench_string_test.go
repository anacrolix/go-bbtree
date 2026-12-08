package bbtree

import (
	"fmt"
	"math/rand"
	"testing"
)

// benchWidth runs string workloads on a tree whose leaves and internal
// nodes have inline keys of widths L and I.
func benchWidth[L, I word](b *testing.B, name string, gen func(r *rand.Rand, i int) string) {
	const n = 1_000_000
	keys := make([]string, n)
	r := rand.New(rand.NewSource(7))
	for i := range keys {
		keys[i] = gen(r, i)
	}
	rand.New(rand.NewSource(1)).Shuffle(n, func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	t := newTree[string, int, L, I](orderedCodec[string]())
	for i := range keys {
		t.set(&keys[i], i)
	}
	rand.New(rand.NewSource(2)).Shuffle(n, func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	b.Run(name+"/Get", func(b *testing.B) {
		for i := 0; b.Loop(); i++ {
			t.get(&keys[i%n])
		}
	})
	b.Run(name+"/DeleteInsert", func(b *testing.B) {
		for i := 0; b.Loop(); i++ {
			t.delete(&keys[i%n])
			t.set(&keys[i%n], i)
		}
	})
	b.Run(name+"/Scan", func(b *testing.B) {
		for b.Loop() {
			c := cursor[string, int, L, I]{t: t}
			c.first()
			c.forward(func(string, int) bool { return true })
		}
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/n, "ns/entry")
	})
}

func BenchmarkStringWidth(b *testing.B) {
	gens := map[string]func(r *rand.Rand, i int) string{
		"paths": func(r *rand.Rand, i int) string { return fmt.Sprintf("/home/user/project/src/file-%08d.go", i) },
		"random": func(r *rand.Rand, i int) string {
			const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
			b := make([]byte, 16)
			for j := range b {
				b[j] = letters[r.Intn(len(letters))]
			}
			return string(b)
		},
		"words": func(r *rand.Rand, i int) string {
			// Few distinct leading words, as in natural-language keys.
			return fmt.Sprintf("%s %s %d", [...]string{"the", "there", "then", "an", "another", "a"}[r.Intn(6)],
				[...]string{"quick", "quiet", "quite", "brown", "broken"}[r.Intn(5)], r.Intn(1<<30))
		},
	}
	for _, kind := range []string{"paths", "random", "words"} {
		benchWidth[uint64, uint64](b, kind+"/8+8", gens[kind])
		benchWidth[uint64, uint32](b, kind+"/8+4", gens[kind])
		benchWidth[uint32, uint32](b, kind+"/4+4", gens[kind])
	}
}
