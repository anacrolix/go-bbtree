package bbtree

import (
	"cmp"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
)

// cloned is a map and the model of what it should hold.
type cloned[K any] struct {
	m   *Map[K, int]
	ref model[K]
}

func (c *cloned[K]) verify(t *testing.T, what string, compare func(a, b K) int) {
	t.Helper()
	if err := c.m.check(); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if c.m.Len() != len(c.ref.keys) {
		t.Fatalf("%s: Len is %d, want %d", what, c.m.Len(), len(c.ref.keys))
	}
	i := 0
	for k, v := range c.m.All() {
		if i >= len(c.ref.keys) || compare(k, c.ref.keys[i]) != 0 || v != c.ref.vals[i] {
			t.Fatalf("%s: entry %d is %v:%v", what, i, k, v)
		}
		i++
	}
	if i != len(c.ref.keys) {
		t.Fatalf("%s: scan gave %d entries, want %d", what, i, len(c.ref.keys))
	}
}

// cloneDifferential keeps several maps that are clones of one another,
// changes them independently, and requires each to keep exactly its own
// entries: a change made through one must never show in another, however
// many nodes they share.
func cloneDifferential[K cmp.Ordered](t *testing.T, gen func(*rand.Rand) K, steps int) {
	t.Helper()
	compare := cmp.Compare[K]
	r := rand.New(rand.NewSource(1))
	maps := []*cloned[K]{{m: New[K, int](), ref: model[K]{cmp: compare}}}
	for step := 0; step < steps; step++ {
		c := maps[r.Intn(len(maps))]
		k := gen(r)
		what := fmt.Sprintf("step %d key %v", step, k)
		// Grow at first, then hold steady, then shrink, so that clones are
		// taken of trees of every height and merges run on shared nodes.
		insertBias := [...]int{85, 55, 50, 20, 60, 10}[step*6/steps]
		switch op := r.Intn(1000); {
		case op < 4:
			// Clone: a new map, or in place of one of the others.
			nc := &cloned[K]{m: c.m.Clone(), ref: model[K]{
				cmp: compare, keys: slices.Clone(c.ref.keys), vals: slices.Clone(c.ref.vals),
			}}
			if len(maps) < 5 {
				maps = append(maps, nc)
			} else {
				maps[r.Intn(len(maps))] = nc
			}
		case op < 6:
			for i, c := range maps {
				c.verify(t, fmt.Sprintf("%s map %d", what, i), compare)
			}
		case op < 800:
			if r.Intn(100) < insertBias {
				old, replaced := c.m.Set(k, step)
				wantOld, wantReplaced := c.ref.set(k, step)
				if replaced != wantReplaced || old != wantOld {
					t.Fatalf("%s: Set gave (%v,%v), want (%v,%v)", what, old, replaced, wantOld, wantReplaced)
				}
			} else {
				if len(c.ref.keys) > 0 && r.Intn(4) != 0 {
					k = c.ref.keys[r.Intn(len(c.ref.keys))]
				}
				old, removed := c.m.Delete(k)
				wantOld, wantRemoved := c.ref.delete(k)
				if removed != wantRemoved || old != wantOld {
					t.Fatalf("%s: Delete(%v) gave (%v,%v), want (%v,%v)", what, k, old, removed, wantOld, wantRemoved)
				}
			}
		default:
			v, ok := c.m.Get(k)
			i, wantOk := c.ref.find(k)
			if ok != wantOk || ok && v != c.ref.vals[i] {
				t.Fatalf("%s: Get gave (%v,%v), want present=%v", what, v, ok, wantOk)
			}
		}
	}
	for i, c := range maps {
		c.verify(t, fmt.Sprintf("end, map %d", i), compare)
	}
	// Drain one map entirely; the others must not notice.
	c := maps[0]
	for len(c.ref.keys) > 0 {
		k := c.ref.keys[r.Intn(len(c.ref.keys))]
		if _, removed := c.m.Delete(k); !removed {
			t.Fatalf("drain: %v not removed", k)
		}
		c.ref.delete(k)
	}
	for i, c := range maps {
		c.verify(t, fmt.Sprintf("after drain, map %d", i), compare)
	}
}

func TestClone(t *testing.T) {
	const steps = 150_000
	t.Run("dense", func(t *testing.T) {
		cloneDifferential(t, func(r *rand.Rand) int { return r.Intn(30_000) }, steps)
	})
	t.Run("wide", func(t *testing.T) {
		cloneDifferential(t, func(r *rand.Rand) uint64 { return r.Uint64() }, steps)
	})
	// Now and then a key far outside the rest: it shortens the prefix every
	// key shares, in the one clone that gets it.
	t.Run("outliers", func(t *testing.T) {
		cloneDifferential(t, func(r *rand.Rand) uint64 {
			if r.Intn(3000) == 0 {
				return uint64(r.Intn(100)) << uint(8*(2+r.Intn(6)))
			}
			return 1<<16 + uint64(r.Intn(20_000))
		}, steps)
	})
	// Mostly ascending, for the append shortcut.
	next := int64(0)
	t.Run("appends", func(t *testing.T) {
		cloneDifferential(t, func(r *rand.Rand) int64 {
			if r.Intn(4) == 0 {
				return next - int64(r.Intn(300))
			}
			next++
			return next
		}, steps)
	})
	long := strings.Repeat("/shared", 8)
	t.Run("strings", func(t *testing.T) {
		cloneDifferential(t, func(r *rand.Rand) string {
			if r.Intn(2000) == 0 {
				return fmt.Sprintf("%c", 'a'+r.Intn(26))
			}
			return fmt.Sprintf("%s/%05d", long, r.Intn(25_000))
		}, steps)
	})
}

func TestCloneEmptyAndSmall(t *testing.T) {
	m := New[int, int]()
	c := m.Clone()
	c.Set(1, 1)
	if m.Len() != 0 || c.Len() != 1 {
		t.Fatalf("clone of empty: lengths %d and %d", m.Len(), c.Len())
	}
	m.Set(2, 2)
	d := m.Clone()
	d.Delete(2)
	m.Set(3, 3)
	if v, ok := m.Get(2); !ok || v != 2 || d.Len() != 0 || c.Has(2) || c.Has(3) {
		t.Fatal("small clones are not independent")
	}
	for _, x := range []*Map[int, int]{m, c, d} {
		if err := x.check(); err != nil {
			t.Fatal(err)
		}
	}
}

// Deleting most of a tall tree merges and refills internal nodes, which
// writes to their siblings as well as to the path. Neither the map deleted
// from nor its clone may see the other's changes.
func TestCloneThenShrink(t *testing.T) {
	const n = 250_000
	build := func() (*Map[int, int], *Map[int, int]) {
		m := New[int, int]()
		for _, k := range rand.New(rand.NewSource(1)).Perm(n) {
			m.Set(k, k)
		}
		if m.t16.height < 2 {
			t.Fatalf("tree of %d is only %d levels tall", n, m.t16.height)
		}
		return m, m.Clone()
	}
	intact := func(what string, m *Map[int, int]) {
		t.Helper()
		if err := m.check(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		i := 0
		for k, v := range m.All() {
			if k != i || v != i {
				t.Fatalf("%s: entry %d is %d:%d", what, i, k, v)
			}
			i++
		}
		if i != n {
			t.Fatalf("%s: %d entries, want %d", what, i, n)
		}
	}
	shrink := func(m *Map[int, int], order []int) {
		for _, k := range order {
			if k%97 != 0 {
				m.Delete(k)
			}
		}
		if err := m.check(); err != nil {
			t.Fatal(err)
		}
		if want := (n + 96) / 97; m.Len() != want {
			t.Fatalf("shrunk map holds %d entries, want %d", m.Len(), want)
		}
	}
	ascending := make([]int, n)
	for i := range ascending {
		ascending[i] = i
	}
	descending := slices.Clone(ascending)
	slices.Reverse(descending)
	random := rand.New(rand.NewSource(2)).Perm(n)
	for name, order := range map[string][]int{"ascending": ascending, "descending": descending, "random": random} {
		t.Run(name, func(t *testing.T) {
			m, c := build()
			shrink(m, order)
			intact("clone, after the original shrank", c)
			m, c = build()
			shrink(c, order)
			intact("original, after the clone shrank", m)
		})
	}
}

// A clone is a snapshot other goroutines may read while the original goes
// on changing. Run with -race.
func TestCloneConcurrentReaders(t *testing.T) {
	m := New[int, int]()
	for i := range 20_000 {
		m.Set(i*2, i)
	}
	var wg sync.WaitGroup
	for round := range 8 {
		snap := m.Clone()
		want := snap.Len()
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, prev := 0, -1
			for k := range snap.All() {
				if k <= prev {
					t.Errorf("round %d: snapshot out of order at %d", round, k)
					return
				}
				prev = k
				n++
			}
			if n != want {
				t.Errorf("round %d: snapshot has %d entries, want %d", round, n, want)
			}
			for i := 0; i < 5000; i++ {
				snap.Get(i * 7)
			}
		}()
		// Meanwhile the original changes everywhere: inserts between
		// existing keys, deletes and appends.
		r := rand.New(rand.NewSource(int64(round)))
		// A key that shares fewer leading bytes than any before it makes
		// the original refit the nodes along its edges.
		m.Set(1<<uint(20+5*round), round)
		for range 15_000 {
			switch k := r.Intn(60_000); r.Intn(3) {
			case 0:
				m.Delete(k)
			default:
				m.Set(k, round)
			}
		}
	}
	wg.Wait()
	if err := m.check(); err != nil {
		t.Fatal(err)
	}
}
