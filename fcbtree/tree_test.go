package fcbtree

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"slices"
	"sort"
	"testing"
)

// gens make keys of different shapes.
var gens = map[string]func(r *rand.Rand) []byte{
	// Short keys over a small alphabet: many are prefixes of others, and
	// one is empty.
	"small": func(r *rand.Rand) []byte {
		k := make([]byte, r.Intn(6))
		for i := range k {
			k[i] = byte(r.Intn(3))
		}
		return k
	},
	// Keys that share more than a key can record.
	"long": func(r *rand.Rand) []byte {
		k := bytes.Repeat([]byte{'a' + byte(r.Intn(2))}, 250+r.Intn(4)*100)
		for range r.Intn(4) {
			k[len(k)-1-r.Intn(12)] = byte(r.Intn(4))
		}
		return append(k, byte(r.Intn(3)))
	},
	"uint64": func(r *rand.Rand) []byte {
		return binary.BigEndian.AppendUint64(nil, r.Uint64())
	},
	"dense": func(r *rand.Rand) []byte {
		return binary.BigEndian.AppendUint32(nil, uint32(r.Intn(20000)))
	},
	// The shape of a composite key: a few low-entropy fields, an index, a
	// hash.
	"composite": func(r *rand.Rand) []byte {
		k := []byte{byte(r.Intn(3)), byte(r.Intn(2))}
		k = binary.BigEndian.AppendUint32(k, uint32(r.Intn(4)))
		k = binary.BigEndian.AppendUint32(k, uint32(r.Intn(3000)))
		var h [20]byte
		h[0], h[19] = byte(r.Intn(4)), byte(r.Intn(4))
		return append(k, h[:]...)
	},
}

// ref is the reference: a map and its keys in order.
type ref struct {
	m    map[string]int
	keys []string
}

func (r *ref) sorted() []string { return r.keys }

func (r *ref) set(k string, v int) {
	if _, ok := r.m[k]; !ok {
		i, _ := slices.BinarySearch(r.keys, k)
		r.keys = slices.Insert(r.keys, i, k)
	}
	r.m[k] = v
}

func (r *ref) delete(k string) {
	if _, ok := r.m[k]; ok {
		i, _ := slices.BinarySearch(r.keys, k)
		r.keys = slices.Delete(r.keys, i, i+1)
		delete(r.m, k)
	}
}

func same(t *testing.T, tr *Tree[int], r *ref) {
	t.Helper()
	if err := tr.check(); err != nil {
		t.Fatal(err)
	}
	keys := r.sorted()
	if tr.Len() != len(keys) {
		t.Fatalf("Len %d, want %d", tr.Len(), len(keys))
	}
	i := 0
	for k, v := range tr.All() {
		if i >= len(keys) || string(k) != keys[i] || v != r.m[keys[i]] {
			t.Fatalf("scan entry %d is %q:%v", i, k, v)
		}
		i++
	}
	if i != len(keys) {
		t.Fatalf("scanned %d, want %d", i, len(keys))
	}
	i = 0
	for v := range tr.Values() {
		if v != r.m[keys[i]] {
			t.Fatalf("value %d is %v", i, v)
		}
		i++
	}
	i = len(keys)
	for k, v := range tr.Backward() {
		i--
		if i < 0 || string(k) != keys[i] || v != r.m[keys[i]] {
			t.Fatalf("backward entry %d is %q:%v", i, k, v)
		}
	}
	if i != 0 {
		t.Fatalf("backward scan stopped at %d", i)
	}
}

// One operation on the tree and the reference, checked. p is the chance in
// 256 that it is a delete rather than a set.
func stepOp(t *testing.T, tr *Tree[int], r *ref, k []byte, op, p int, v int) {
	t.Helper()
	want, has := r.m[string(k)]
	switch {
	case op < p:
		old, removed := tr.Delete(k)
		if removed != has || old != want {
			t.Fatalf("Delete(%q) = %v, %v; want %v, %v", k, old, removed, want, has)
		}
		r.delete(string(k))
	case op < 232:
		old, replaced := tr.Set(k, v)
		if replaced != has || old != want {
			t.Fatalf("Set(%q) = %v, %v; want %v, %v", k, old, replaced, want, has)
		}
		r.set(string(k), v)
	case op < 244:
		got, ok := tr.Get(k)
		if ok != has || got != want {
			t.Fatalf("Get(%q) = %v, %v; want %v, %v", k, got, ok, want, has)
		}
	case op < 250:
		keys := r.sorted()
		i := sort.SearchStrings(keys, string(k))
		n := 0
		for gk, gv := range tr.Ascend(k) {
			if i+n >= len(keys) || string(gk) != keys[i+n] || gv != r.m[keys[i+n]] {
				t.Fatalf("Ascend(%q) entry %d is %q:%v", k, n, gk, gv)
			}
			if n++; n == 40 {
				break
			}
		}
		if n < 40 && i+n != len(keys) {
			t.Fatalf("Ascend(%q) gave %d entries, want %d", k, n, len(keys)-i)
		}
	default:
		keys := r.sorted()
		i := sort.SearchStrings(keys, string(k))
		if i == len(keys) || keys[i] != string(k) {
			i--
		}
		n := 0
		for gk, gv := range tr.Descend(k) {
			if i-n < 0 || string(gk) != keys[i-n] || gv != r.m[keys[i-n]] {
				t.Fatalf("Descend(%q) entry %d is %q:%v", k, n, gk, gv)
			}
			if n++; n == 40 {
				break
			}
		}
		if n < 40 && i-n != -1 {
			t.Fatalf("Descend(%q) gave %d entries, want %d", k, n, i+1)
		}
	}
}

func TestDifferential(t *testing.T) {
	steps := 60000
	if testing.Short() {
		steps = 10000
	}
	for name, gen := range gens {
		t.Run(name, func(t *testing.T) {
			rnd := rand.New(rand.NewSource(1))
			var tr Tree[int]
			r := &ref{m: map[string]int{}}
			// Grow, churn, then shrink to nothing.
			for phase, p := range []int{20, 116, 180} {
				for i := range steps {
					k, op := gen(rnd), rnd.Intn(256)
					if op < p && len(r.keys) > 0 && rnd.Intn(4) > 0 {
						// Mostly delete keys that are there.
						k = []byte(r.keys[rnd.Intn(len(r.keys))])
					}
					stepOp(t, &tr, r, k, op, p, i)
					if i%997 == 0 {
						same(t, &tr, r)
					}
				}
				same(t, &tr, r)
				t.Logf("phase %d: %d entries, height %d", phase, tr.Len(), tr.height)
			}
			rest := slices.Clone(r.sorted())
			rnd.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
			for i, k := range rest {
				stepOp(t, &tr, r, []byte(k), 0, 1, 0)
				if i%997 == 0 {
					same(t, &tr, r)
				}
			}
			same(t, &tr, r)
			if tr.height != 0 {
				t.Fatalf("empty tree has height %d", tr.height)
			}
		})
	}
}

func TestAscendingAndDescendingInserts(t *testing.T) {
	const n = 100000
	for _, down := range []bool{false, true} {
		var tr Tree[int]
		for i := range n {
			if down {
				i = n - 1 - i
			}
			tr.Set(binary.BigEndian.AppendUint32(nil, uint32(i)), i)
		}
		if err := tr.check(); err != nil {
			t.Fatal(err)
		}
		i := 0
		for k, v := range tr.All() {
			if v != i || binary.BigEndian.Uint32(k) != uint32(i) {
				t.Fatalf("entry %d is %x:%d", i, k, v)
			}
			i++
		}
		leaves := 0
		for lf := tr.head; lf != nil; lf = lf.next {
			leaves++
		}
		t.Logf("down=%v: %d leaves, %.0f%% full, height %d", down, leaves, 100*float64(n)/float64(leaves*maxKeys), tr.height)
		for i := range n {
			if down {
				i = n - 1 - i
			}
			if v, ok := tr.Delete(binary.BigEndian.AppendUint32(nil, uint32(i))); !ok || v != i {
				t.Fatalf("Delete(%d) = %v, %v", i, v, ok)
			}
		}
		if err := tr.check(); err != nil || tr.Len() != 0 {
			t.Fatal(err, tr.Len())
		}
	}
}

func TestCursor(t *testing.T) {
	var tr Tree[int]
	c := tr.Cursor()
	if c.First() || c.Last() || c.Seek(nil) || c.SeekLE([]byte("x")) || c.Next() || c.Prev() {
		t.Fatal("cursor moved in an empty tree")
	}
	for i := range 1000 {
		tr.Set(binary.BigEndian.AppendUint16(nil, uint16(2*i)), i)
	}
	c = tr.Cursor()
	// Walk forwards reading every other key, then backwards.
	i := 0
	for ok := c.First(); ok; ok = c.Next() {
		if i%2 == 0 || i%7 == 0 {
			if got := binary.BigEndian.Uint16(c.Key()); int(got) != 2*i {
				t.Fatalf("key %d is %d", i, got)
			}
		}
		if c.Value() != i {
			t.Fatalf("value %d is %d", i, c.Value())
		}
		i++
	}
	if i != 1000 || c.Valid() {
		t.Fatal(i)
	}
	for ok := c.Last(); ok; ok = c.Prev() {
		i--
		if got := binary.BigEndian.Uint16(c.Key()); int(got) != 2*i {
			t.Fatalf("key %d is %d", i, got)
		}
	}
	if i != 0 {
		t.Fatal(i)
	}
	if !c.Seek(binary.BigEndian.AppendUint16(nil, 501)) || c.Value() != 251 {
		t.Fatal("Seek")
	}
	if !c.SeekLE(binary.BigEndian.AppendUint16(nil, 501)) || c.Value() != 250 {
		t.Fatal("SeekLE")
	}
	c.SetValue(-1)
	if v, _ := tr.Get(binary.BigEndian.AppendUint16(nil, 500)); v != -1 {
		t.Fatal("SetValue")
	}
	if c.Seek([]byte{0xff, 0xff}) || c.SeekLE(nil) {
		t.Fatal("seek past the ends")
	}
}

type point struct {
	x  int32
	y  uint16
	id string
}

func TestMap(t *testing.T) {
	m := NewMap[point, string](func(b []byte, p point) []byte {
		b = binary.BigEndian.AppendUint32(b, uint32(p.x)^(1<<31))
		return binary.BigEndian.AppendUint16(b, ^p.y) // y descending
	})
	rnd := rand.New(rand.NewSource(2))
	want := map[[2]int]point{}
	for range 5000 {
		p := point{int32(rnd.Intn(200) - 100), uint16(rnd.Intn(50)), "v"}
		p.id = string(rune('a' + rnd.Intn(26)))
		_, had := want[[2]int{int(p.x), int(p.y)}]
		if _, replaced := m.Set(p, p.id); replaced != had {
			t.Fatal("Set")
		}
		want[[2]int{int(p.x), int(p.y)}] = p
	}
	if m.Len() != len(want) {
		t.Fatal(m.Len(), len(want))
	}
	var prev *point
	n := 0
	for k, v := range m.All() {
		if w := want[[2]int{int(k.x), int(k.y)}]; w != k || v != k.id {
			t.Fatalf("%v: %v, want %v", k, v, w)
		}
		if prev != nil && !(prev.x < k.x || prev.x == k.x && prev.y > k.y) {
			t.Fatalf("%v before %v", *prev, k)
		}
		prev = &k
		n++
	}
	if n != len(want) {
		t.Fatal(n)
	}
	lo, _, _ := m.Min()
	hi, _, _ := m.Max()
	for k := range m.Ascend(point{x: -1000}) {
		if k != lo {
			t.Fatal("Ascend", k, lo)
		}
		break
	}
	for k := range m.Descend(point{x: 1000}) {
		if k != hi {
			t.Fatal("Descend", k, hi)
		}
		break
	}
	n = 0
	for range m.Backward() {
		n++
	}
	if n != len(want) {
		t.Fatal(n)
	}
	for _, p := range want {
		if v, ok := m.Get(p); !ok || v != p.id || !m.Has(p) {
			t.Fatal("Get", p)
		}
		if v, ok := m.Delete(p); !ok || v != p.id {
			t.Fatal("Delete", p)
		}
	}
	if m.Len() != 0 {
		t.Fatal(m.Len())
	}
	if _, _, ok := m.Min(); ok {
		t.Fatal("Min of empty map")
	}
}
