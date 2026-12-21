package bbtree

import (
	"cmp"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// model is the reference the map is compared against: a sorted slice of
// keys and their values.
type model[K any] struct {
	cmp  func(a, b K) int
	keys []K
	vals []int
}

func (m *model[K]) find(k K) (int, bool) {
	return slices.BinarySearchFunc(m.keys, k, m.cmp)
}

func (m *model[K]) set(k K, v int) (int, bool) {
	i, ok := m.find(k)
	if ok {
		old := m.vals[i]
		m.vals[i] = v
		return old, true
	}
	m.keys = slices.Insert(m.keys, i, k)
	m.vals = slices.Insert(m.vals, i, v)
	return 0, false
}

func (m *model[K]) delete(k K) (int, bool) {
	i, ok := m.find(k)
	if !ok {
		return 0, false
	}
	old := m.vals[i]
	m.keys = slices.Delete(m.keys, i, i+1)
	m.vals = slices.Delete(m.vals, i, i+1)
	return old, true
}

// differential runs random operations on a map and on the model, requires
// that every result agrees, and checks the tree's invariants as it goes.
// The mix of inserts and deletes changes in phases, so that the tree grows
// tall and then drains to empty.
func differential[K any](t *testing.T, m *Map[K, int], compare func(a, b K) int, gen func(*rand.Rand) K, steps int) {
	t.Helper()
	r := rand.New(rand.NewSource(1))
	ref := &model[K]{cmp: compare}
	same := func(a, b K) bool { return compare(a, b) == 0 }

	atEntry := func(what string, it *Iter[K, int], i int) {
		t.Helper()
		if i < 0 || i >= len(ref.keys) {
			if it.Valid() {
				t.Fatalf("%s: iterator at %v, want none", what, it.Key())
			}
			return
		}
		if !it.Valid() {
			t.Fatalf("%s: iterator at nothing, want %v", what, ref.keys[i])
		}
		if !same(it.Key(), ref.keys[i]) || it.Value() != ref.vals[i] {
			t.Fatalf("%s: iterator at %v:%v, want %v:%v", what, it.Key(), it.Value(), ref.keys[i], ref.vals[i])
		}
	}
	fullScan := func(what string) {
		t.Helper()
		if err := m.check(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		i := 0
		for k, v := range m.All() {
			if i >= len(ref.keys) || !same(k, ref.keys[i]) || v != ref.vals[i] {
				t.Fatalf("%s: forward scan differs at %d: got %v:%v", what, i, k, v)
			}
			i++
		}
		if i != len(ref.keys) {
			t.Fatalf("%s: forward scan gave %d entries, want %d", what, i, len(ref.keys))
		}
		for k, v := range m.Backward() {
			i--
			if i < 0 || !same(k, ref.keys[i]) || v != ref.vals[i] {
				t.Fatalf("%s: backward scan differs at %d: got %v:%v", what, i, k, v)
			}
		}
		if i != 0 {
			t.Fatalf("%s: backward scan stopped %d entries early", what, i)
		}
	}

	for step := 0; step < steps; step++ {
		// Phases: grow, churn, drain, and again.
		insertBias := [...]int{80, 50, 15, 70, 50, 5}[step*6/steps]
		k := gen(r)
		what := fmt.Sprintf("step %d key %v", step, k)
		switch op := r.Intn(100); {
		case op < 70:
			if r.Intn(100) < insertBias {
				old, replaced := m.Set(k, step)
				wantOld, wantReplaced := ref.set(k, step)
				if replaced != wantReplaced || old != wantOld {
					t.Fatalf("%s: Set gave (%v,%v), want (%v,%v)", what, old, replaced, wantOld, wantReplaced)
				}
			} else {
				// Delete a key that is present half the time.
				if len(ref.keys) > 0 && r.Intn(2) == 0 {
					k = ref.keys[r.Intn(len(ref.keys))]
				}
				old, removed := m.Delete(k)
				wantOld, wantRemoved := ref.delete(k)
				if removed != wantRemoved || old != wantOld {
					t.Fatalf("%s: Delete(%v) gave (%v,%v), want (%v,%v)", what, k, old, removed, wantOld, wantRemoved)
				}
			}
		case op < 85:
			v, ok := m.Get(k)
			i, wantOk := ref.find(k)
			if ok != wantOk || ok && v != ref.vals[i] {
				t.Fatalf("%s: Get gave (%v,%v), want present=%v", what, v, ok, wantOk)
			}
		case op < 88:
			// Ranges from k: a few entries each way, and Min and Max.
			i, found := ref.find(k)
			j := i
			for gk, gv := range m.Ascend(k) {
				if j >= len(ref.keys) || !same(gk, ref.keys[j]) || gv != ref.vals[j] {
					t.Fatalf("%s: Ascend entry %d is %v:%v", what, j-i, gk, gv)
				}
				if j++; j == i+70 {
					break
				}
			}
			if j < min(i+70, len(ref.keys)) {
				t.Fatalf("%s: Ascend stopped after %d entries", what, j-i)
			}
			j = i - 1
			if found {
				j = i
			}
			stop := max(j-70, -1)
			for gk, gv := range m.Descend(k) {
				if j < 0 || !same(gk, ref.keys[j]) || gv != ref.vals[j] {
					t.Fatalf("%s: Descend at %d is %v:%v", what, j, gk, gv)
				}
				if j--; j == stop {
					break
				}
			}
			if j != stop {
				t.Fatalf("%s: Descend stopped at %d, want %d", what, j, stop)
			}
			minK, minV, okMin := m.Min()
			maxK, maxV, okMax := m.Max()
			if n := len(ref.keys); n == 0 {
				if okMin || okMax {
					t.Fatalf("%s: empty map has Min or Max", what)
				}
			} else if !okMin || !okMax || !same(minK, ref.keys[0]) || minV != ref.vals[0] ||
				!same(maxK, ref.keys[n-1]) || maxV != ref.vals[n-1] {
				t.Fatalf("%s: Min %v:%v Max %v:%v, want %v:%v and %v:%v", what, minK, minV, maxK, maxV,
					ref.keys[0], ref.vals[0], ref.keys[n-1], ref.vals[n-1])
			}
		default:
			i, found := ref.find(k)
			it := m.Iter()
			it.Seek(k)
			atEntry(what+" Seek", &it, i)
			if it.Valid() {
				it.Next()
				atEntry(what+" Seek+Next", &it, i+1)
			}
			it.SeekLT(k)
			atEntry(what+" SeekLT", &it, i-1)
			if it.Valid() {
				it.Prev()
				atEntry(what+" SeekLT+Prev", &it, i-2)
			}
			le := i - 1
			if found {
				le = i
			}
			it.SeekLE(k)
			atEntry(what+" SeekLE", &it, le)
		}
		if m.Len() != len(ref.keys) {
			t.Fatalf("%s: Len is %d, want %d", what, m.Len(), len(ref.keys))
		}
		if step%2000 == 0 {
			fullScan(what)
		} else if step%64 == 0 {
			if err := m.check(); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
		}
	}
	fullScan("end")
	// Drain what is left, in random order, down to the empty tree.
	for len(ref.keys) > 0 {
		k := ref.keys[r.Intn(len(ref.keys))]
		old, removed := m.Delete(k)
		wantOld, _ := ref.delete(k)
		if !removed || old != wantOld {
			t.Fatalf("drain: Delete(%v) gave (%v,%v), want (%v,true)", k, old, removed, wantOld)
		}
		if len(ref.keys)%512 == 0 {
			if err := m.check(); err != nil {
				t.Fatalf("drain at %d: %v", len(ref.keys), err)
			}
		}
	}
	if m.Len() != 0 {
		t.Fatalf("drained map has length %d", m.Len())
	}
	if _, _, ok := m.Min(); ok {
		t.Fatal("drained map has a minimum")
	}
	// And it works again after emptying.
	k := gen(r)
	m.Set(k, 7)
	if v, ok := m.Get(k); !ok || v != 7 {
		t.Fatalf("after drain: Get gave (%v,%v)", v, ok)
	}
	if err := m.check(); err != nil {
		t.Fatalf("after drain: %v", err)
	}
}

func ordered[K cmp.Ordered](t *testing.T, name string, steps int, gen func(*rand.Rand) K) {
	t.Run(name, func(t *testing.T) {
		differential(t, New[K, int](), cmp.Compare[K], gen, steps)
	})
}

const steps = 120_000

type myInt int32
type myString string

func TestIntegers(t *testing.T) {
	ordered(t, "int/wide", steps, func(r *rand.Rand) int { return int(r.Uint64()) })
	ordered(t, "int/dense", steps, func(r *rand.Rand) int { return r.Intn(40_000) - 20_000 })
	ordered(t, "int/tiny", steps, func(r *rand.Rand) int { return r.Intn(300) })
	ordered(t, "uint64/wide", steps, func(r *rand.Rand) uint64 { return r.Uint64() })
	ordered(t, "uint64/high", steps, func(r *rand.Rand) uint64 { return ^uint64(0) - uint64(r.Intn(50_000)) })
	// Clusters: a few high bytes, then a narrow range, so that nodes get
	// prefixes of many lengths.
	ordered(t, "uint64/clusters", steps, func(r *rand.Rand) uint64 {
		return uint64(r.Intn(6))<<56 | uint64(r.Intn(3))<<24 | uint64(r.Intn(9000))
	})
	// Keys that differ only above or only below any two-byte window.
	ordered(t, "uint64/sparse-bits", steps, func(r *rand.Rand) uint64 {
		return uint64(r.Intn(200))<<uint(8*r.Intn(8)) | uint64(r.Intn(4))
	})
	ordered(t, "int64/signs", steps, func(r *rand.Rand) int64 {
		switch r.Intn(4) {
		case 0:
			return math.MinInt64 + int64(r.Intn(5000))
		case 1:
			return math.MaxInt64 - int64(r.Intn(5000))
		}
		return int64(r.Intn(10_000)) - 5000
	})
	ordered(t, "int8", steps/4, func(r *rand.Rand) int8 { return int8(r.Intn(256)) })
	ordered(t, "uint8", steps/4, func(r *rand.Rand) uint8 { return uint8(r.Intn(256)) })
	ordered(t, "int16", steps, func(r *rand.Rand) int16 { return int16(r.Intn(1 << 16)) })
	ordered(t, "uint32", steps, func(r *rand.Rand) uint32 { return r.Uint32() >> uint(r.Intn(24)) })
	ordered(t, "named", steps, func(r *rand.Rand) myInt { return myInt(r.Intn(30_000)) - 15_000 })
}

func TestFloats(t *testing.T) {
	special := []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, math.Copysign(0, -1),
		math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64, math.MaxFloat64, -math.MaxFloat64}
	ordered(t, "float64", steps, func(r *rand.Rand) float64 {
		switch r.Intn(10) {
		case 0:
			return special[r.Intn(len(special))]
		case 1:
			return r.NormFloat64() * 1e300
		}
		return float64(r.Intn(20_000)-10_000) / 8
	})
	ordered(t, "float32", steps, func(r *rand.Rand) float32 {
		if r.Intn(10) == 0 {
			return float32(special[r.Intn(len(special))])
		}
		return float32(r.Intn(20_000)-10_000) / 8
	})
}

func TestStrings(t *testing.T) {
	const letters = "abc"
	short := func(r *rand.Rand, n int) string {
		b := make([]byte, r.Intn(n+1))
		for i := range b {
			b[i] = letters[r.Intn(len(letters))]
		}
		return string(b)
	}
	ordered(t, "short", steps, func(r *rand.Rand) string { return short(r, 9) })
	ordered(t, "numbers", steps, func(r *rand.Rand) string { return fmt.Sprintf("key-%07d", r.Intn(60_000)) })
	// A shared prefix longer than any node skips, then ties in every window.
	long := strings.Repeat("/a/long/shared/directory", 4)
	ordered(t, "long-prefix", steps, func(r *rand.Rand) string {
		return long + fmt.Sprintf("/%d/%s", r.Intn(40), short(r, 6))
	})
	// Zero bytes, and keys that are prefixes of one another: their padded
	// encodings tie, and only a full comparison orders them.
	ordered(t, "zeros", steps, func(r *rand.Rand) string {
		b := make([]byte, r.Intn(12))
		for i := range b {
			b[i] = byte(r.Intn(2))
		}
		return string(b)
	})
	ordered(t, "mixed", steps, func(r *rand.Rand) string {
		switch r.Intn(3) {
		case 0:
			return short(r, 3)
		case 1:
			return long[:r.Intn(len(long))]
		}
		b := make([]byte, 1+r.Intn(20))
		r.Read(b)
		return string(b)
	})
	ordered(t, "named", steps, func(r *rand.Rand) myString { return myString(short(r, 8)) })
}

type pair struct{ a, b uint32 }

func comparePair(x, y pair) int {
	if c := cmp.Compare(x.a, y.a); c != 0 {
		return c
	}
	return cmp.Compare(x.b, y.b)
}

func genPair(r *rand.Rand) pair {
	return pair{uint32(r.Intn(50)) << uint(8*r.Intn(4)), uint32(r.Intn(3000))}
}

func TestFunc(t *testing.T) {
	differential(t, NewFunc[pair, int](comparePair), comparePair, genPair, steps)
}

func TestInline(t *testing.T) {
	window := func(k pair, offset int) uint64 {
		if offset >= 8 {
			return 0
		}
		return (uint64(k.a)<<32 | uint64(k.b)) << (8 * uint(offset))
	}
	differential(t, NewInline[pair, int](comparePair, window), comparePair, genPair, steps)
}

// An encoding coarser than the order: keys with equal encodings must still
// be told apart by compare.
func TestInlineCoarse(t *testing.T) {
	window := func(k pair, offset int) uint64 {
		if offset >= 4 {
			return 0
		}
		return uint64(k.a) << 32 << (8 * uint(offset))
	}
	differential(t, NewInline[pair, int](comparePair, window), comparePair, genPair, steps)
}

func TestOrderedInserts(t *testing.T) {
	for _, n := range []int{1, 47, 48, 49, 5000, 300_000} {
		up, down := New[int, int](), New[uint32, int]()
		for i := 0; i < n; i++ {
			up.Set(i, i)
			down.Set(uint32(n-i), i)
		}
		if err := up.check(); err != nil {
			t.Fatalf("ascending %d: %v", n, err)
		}
		if err := down.check(); err != nil {
			t.Fatalf("descending %d: %v", n, err)
		}
		i := 0
		for k, v := range up.All() {
			if k != i || v != i {
				t.Fatalf("ascending %d: entry %d is %d:%d", n, i, k, v)
			}
			i++
		}
		if i != n || down.Len() != n {
			t.Fatalf("ascending %d: scanned %d, descending holds %d", n, i, down.Len())
		}
	}
}

func TestEmpty(t *testing.T) {
	m := New[string, int]()
	if _, ok := m.Get("x"); ok || m.Len() != 0 {
		t.Fatal("empty map has an entry")
	}
	if _, removed := m.Delete("x"); removed {
		t.Fatal("deleted from an empty map")
	}
	it := m.Iter()
	if it.First() || it.Last() || it.Seek("x") || it.SeekLT("x") || it.SeekLE("x") {
		t.Fatal("iterator found an entry in an empty map")
	}
	for range m.All() {
		t.Fatal("empty map yielded an entry")
	}
	m.Set("", 1)
	if v, ok := m.Get(""); !ok || v != 1 {
		t.Fatal("empty string key not found")
	}
	m.Clear()
	if m.Len() != 0 || m.Has("") {
		t.Fatal("Clear left an entry")
	}
}

// Mostly ascending keys, with deletes and earlier keys mixed in: appends to
// the rightmost leaf take a shortcut that every other change must undo. The
// earlier keys are mostly recent ones, so that inserts and deletes land in
// the rightmost leaves, and now and then a key jumps far ahead, past what
// every key so far shares.
func TestAppends(t *testing.T) {
	next := int64(0)
	ordered(t, "int64", steps, func(r *rand.Rand) int64 {
		switch r.Intn(40) {
		case 0:
			next += 1 << uint(r.Intn(44))
		case 1, 2, 3:
			return r.Int63n(next + 1)
		case 4, 5, 6, 7, 8, 9, 10, 11, 12, 13:
			return next - int64(r.Intn(150))
		}
		next += 1 + int64(r.Intn(2))
		return next
	})
	seq := 0
	ordered(t, "string", steps, func(r *rand.Rand) string {
		switch r.Intn(40) {
		case 0:
			seq += 1 << uint(r.Intn(20))
		case 1, 2, 3:
			return fmt.Sprintf("log/%09d", r.Intn(seq+1))
		case 4, 5, 6, 7, 8, 9, 10, 11, 12, 13:
			return fmt.Sprintf("log/%09d", max(seq-r.Intn(150), 0))
		}
		seq++
		return fmt.Sprintf("log/%09d", seq)
	})
	// Descending, for the other border.
	prev := int64(1) << 40
	ordered(t, "descending", steps, func(r *rand.Rand) int64 {
		if r.Intn(4) == 0 {
			return prev + int64(r.Intn(150))
		}
		prev -= 1 + int64(r.Intn(3))
		return prev
	})
}

func TestClearAfterAppends(t *testing.T) {
	m := New[int, int]()
	for round := range 3 {
		for i := range 1000 {
			m.Set(i, round)
		}
		if err := m.check(); err != nil {
			t.Fatal(err)
		}
		if n := m.Len(); n != 1000 {
			t.Fatalf("round %d: %d entries, want 1000", round, n)
		}
		for i := range 1000 {
			if v, ok := m.Get(i); !ok || v != round {
				t.Fatalf("round %d: Get(%d) = %v, %v", round, i, v, ok)
			}
		}
		m.Clear()
	}
}

// The append shortcut remembers the rightmost leaf. Each case here changes
// the tree in a way that must drop or keep that memory correctly, then
// appends again.
func TestAppendShortcut(t *testing.T) {
	verify := func(t *testing.T, m *Map[int, int], want map[int]int) {
		t.Helper()
		if err := m.check(); err != nil {
			t.Fatal(err)
		}
		if m.Len() != len(want) {
			t.Fatalf("map holds %d entries, want %d", m.Len(), len(want))
		}
		for k, v := range want {
			if got, ok := m.Get(k); !ok || got != v {
				t.Fatalf("Get(%d) = %v, %v; want %v", k, got, ok, v)
			}
		}
	}
	// fill appends even keys until the remembered leaf holds exactly n.
	fill := func(t *testing.T, m *Map[int, int], want map[int]int, n int) (next int) {
		t.Helper()
		for m.t16.last == nil || int(m.t16.last.n) != n || next < 2000 {
			m.Set(next, next)
			want[next] = next
			next += 2
		}
		return next
	}

	t.Run("split in the middle", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap)
		// An odd key inside the full rightmost leaf splits it down the
		// middle; later appends belong to the new right half.
		m.Set(next-31, -1)
		want[next-31] = -1
		for i := 0; i < 200; i++ {
			m.Set(next+i, i)
			want[next+i] = i
		}
		verify(t, m, want)
	})
	t.Run("merged away", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap-5)
		// Delete downward from the top until the rightmost leaves have
		// merged several times over.
		for k := next - 2; k > next-1200; k -= 2 {
			m.Delete(k)
			delete(want, k)
		}
		for i := 0; i < 300; i++ {
			m.Set(next+i, i)
			want[next+i] = i
		}
		verify(t, m, want)
	})
	t.Run("deletes elsewhere", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap-5)
		// A sliding window: each append is followed by a delete at the
		// other end, which must not cost the appends their shortcut.
		for i := 0; i < 300; i++ {
			m.Set(next+2*i, i)
			want[next+2*i] = i
			m.Delete(2 * i)
			delete(want, 2*i)
			if m.t16.last == nil {
				t.Fatalf("step %d: a delete in another leaf dropped the remembered leaf", i)
			}
		}
		verify(t, m, want)
	})
	t.Run("merged into its left neighbour", func(t *testing.T) {
		// Two leaves, the right one remembered. Deletes from the left one
		// make it take the right one in, and the root collapses.
		m, want := New[int, int](), map[int]int{}
		for i := range leafCap + 1 {
			m.Set(i, i)
			want[i] = i
		}
		for i := range leafCap + 1 - 2*minLeaf + 1 {
			m.Delete(i)
			delete(want, i)
		}
		if m.t16.last == nil {
			t.Fatal("the merge dropped the remembered leaf")
		}
		for i := leafCap + 1; i < leafCap+300; i++ {
			m.Set(i, i)
			want[i] = i
		}
		verify(t, m, want)
	})
	t.Run("past the shared prefix", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap-5)
		// A key far above every other shares fewer leading bytes with them
		// than they share with each other.
		m.Set(next<<30, 1)
		want[next<<30] = 1
		verify(t, m, want)
	})
	t.Run("cleared", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap-5)
		m.Clear()
		clear(want)
		for i := 0; i < 300; i++ {
			m.Set(next+i, i)
			want[next+i] = i
		}
		verify(t, m, want)
	})
	t.Run("emptied by deletes", func(t *testing.T) {
		m, want := New[int, int](), map[int]int{}
		next := fill(t, m, want, leafCap-5)
		for k := range want {
			m.Delete(k)
		}
		clear(want)
		for i := 0; i < 300; i++ {
			m.Set(next+i, i)
			want[next+i] = i
		}
		verify(t, m, want)
	})
}
