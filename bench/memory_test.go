package bench

import (
	"math/rand"
	"runtime"
	"testing"
)

// TestMemory reports the heap each map holds per entry, for a million
// random uint64 keys with int values.
func TestMemory(t *testing.T) {
	const n = 1_000_000
	keys := make([]uint64, n)
	r := rand.New(rand.NewSource(1))
	for i := range keys {
		keys[i] = r.Uint64()
	}
	for _, im := range impls[uint64]() {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		m := im.new()
		for i, k := range keys {
			m.set(k, i)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		t.Logf("%-10s %5.1f bytes/entry", im.name, float64(after.HeapAlloc-before.HeapAlloc)/n)
		runtime.KeepAlive(m)
	}
}
