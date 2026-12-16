package fcbtree

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"unsafe"
)

// Other places to keep values, to compare with Tree, which keeps them in
// its leaves. See BenchmarkValueLayout and the README.

// valueTree is what the comparison needs of a tree.
type valueTree[V any] interface {
	Set(key []byte, v V) (V, bool)
	Get(key []byte) (V, bool)
	Delete(key []byte) (V, bool)
	scanValues(yield func(V) bool)
}

func (t *Tree[V]) scanValues(yield func(V) bool) { t.Values()(yield) }

// slabTree keeps values out of the tree altogether, in a slab. The tree
// holds four-byte handles.
type slabTree[V any] struct {
	t    Tree[uint32]
	vals []V
	free []uint32
}

func (t *slabTree[V]) Set(key []byte, v V) (old V, replaced bool) {
	var h uint32
	if n := len(t.free); n > 0 {
		h, t.free = t.free[n-1], t.free[:n-1]
	} else {
		h = uint32(len(t.vals))
		t.vals = append(t.vals, v)
	}
	was, replaced := t.t.Set(key, h)
	if replaced {
		old = t.vals[was]
		t.free = append(t.free, was)
	}
	t.vals[h] = v
	return old, replaced
}

func (t *slabTree[V]) Get(key []byte) (v V, ok bool) {
	h, ok := t.t.Get(key)
	if ok {
		v = t.vals[h]
	}
	return v, ok
}

func (t *slabTree[V]) Delete(key []byte) (v V, ok bool) {
	h, ok := t.t.Delete(key)
	if ok {
		var zero V
		v, t.vals[h] = t.vals[h], zero
		t.free = append(t.free, h)
	}
	return v, ok
}

func (t *slabTree[V]) scanValues(yield func(V) bool) {
	for h := range t.t.Values() {
		if !yield(t.vals[h]) {
			return
		}
	}
}

// bTree is a B-tree in the older sense: every node holds entries, and an
// inner node's entries divide its children. Keys are front coded in each
// node as Tree's are, and a node's values are in an array beside them.
type bTree[V any] struct {
	root    unsafe.Pointer // *bLeaf[V] if height is zero, else *bInner[V]
	height  int
	length  int
	scratch []byte
	sep     [2][]byte
	path    [maxHeight + 1]bStep
}

type bLeaf[V any] struct {
	block
	vals [maxKeys]V
}

type bInner[V any] struct {
	bLeaf[V]
	kids [maxKeys + 1]unsafe.Pointer
}

// bStep is a node above the leaves and the child taken from it.
type bStep struct {
	node unsafe.Pointer
	i    int
}

func (t *bTree[V]) Get(key []byte) (v V, ok bool) {
	p := t.root
	if p == nil {
		return v, false
	}
	for h := t.height; ; h-- {
		n := (*bLeaf[V])(p)
		i, found, _, _ := n.search(key)
		if found {
			return n.vals[i], true
		}
		if h == 0 {
			return v, false
		}
		p = (*bInner[V])(p).kids[i]
	}
}

// add inserts an entry and, in an inner node, the child to its right.
func (t *bTree[V]) add(p unsafe.Pointer, h int, key []byte, v V, right unsafe.Pointer) {
	n := (*bLeaf[V])(p)
	i, _, m, s := n.search(key)
	copy(n.vals[i+1:n.n+1], n.vals[i:n.n])
	n.vals[i] = v
	if h > 0 {
		in := (*bInner[V])(p)
		copy(in.kids[i+2:n.n+2], in.kids[i+1:n.n+1])
		in.kids[i+1] = right
	}
	n.insertAt(i, key, m, s)
}

func (t *bTree[V]) Set(key []byte, v V) (old V, replaced bool) {
	if t.root == nil {
		t.root = unsafe.Pointer(new(bLeaf[V]))
	}
	p := t.root
	for h := t.height; ; h-- {
		n := (*bLeaf[V])(p)
		i, found, _, _ := n.search(key)
		if found {
			old, n.vals[i] = n.vals[i], v
			return old, true
		}
		if h == 0 {
			break
		}
		t.path[h] = bStep{p, i}
		p = (*bInner[V])(p).kids[i]
	}
	t.length++
	var right unsafe.Pointer
	for h := 0; ; h++ {
		n := (*bLeaf[V])(p)
		if n.n < maxKeys {
			t.add(p, h, key, v, right)
			return old, false
		}
		// Split: the middle entry goes up.
		const k = maxKeys / 2
		up := n.appendKey(t.sep[h&1][:0], k)
		t.sep[h&1] = up
		upVal := n.vals[k]
		var r unsafe.Pointer
		if h == 0 {
			rl := new(bLeaf[V])
			n.splitAt(k+1, &rl.block)
			copy(rl.vals[:], n.vals[k+1:])
			r = unsafe.Pointer(rl)
		} else {
			in, ri := (*bInner[V])(p), new(bInner[V])
			n.splitAt(k+1, &ri.block)
			copy(ri.vals[:], n.vals[k+1:])
			copy(ri.kids[:], in.kids[k+1:])
			clear(in.kids[k+1:])
			r = unsafe.Pointer(ri)
		}
		clear(n.vals[k:])
		n.truncate(k)
		if bytes.Compare(key, up) < 0 {
			t.add(p, h, key, v, right)
		} else {
			t.add(r, h, key, v, right)
		}
		key, v, right = up, upVal, r
		if h == t.height {
			root := new(bInner[V])
			root.kids[0] = t.root
			t.root = unsafe.Pointer(root)
			t.height++
			t.add(t.root, h+1, key, v, right)
			return old, false
		}
		p = t.path[h+1].node
	}
}

func (t *bTree[V]) Delete(key []byte) (old V, removed bool) {
	p := t.root
	if p == nil {
		return old, false
	}
	var zero V
	for h := t.height; ; h-- {
		n := (*bLeaf[V])(p)
		i, found, _, _ := n.search(key)
		if found {
			old = n.vals[i]
			if h == 0 {
				n.deleteAt(i)
				copy(n.vals[i:], n.vals[i+1:n.n+1])
				n.vals[n.n] = zero
				break
			}
			// The entry before it, the last under the child to its
			// left, takes its place.
			t.path[h] = bStep{p, i}
			q := (*bInner[V])(p).kids[i]
			for g := h - 1; g > 0; g-- {
				in := (*bInner[V])(q)
				t.path[g] = bStep{q, in.n}
				q = in.kids[in.n]
			}
			lf := (*bLeaf[V])(q)
			last := lf.n - 1
			t.scratch = lf.appendKey(t.scratch[:0], last)
			n.deleteAt(i)
			n.insertAt(i, t.scratch, n.sharedBefore(i, t.scratch), n.sharedAt(i, t.scratch))
			n.vals[i] = lf.vals[last]
			lf.vals[last] = zero
			lf.truncate(last)
			break
		}
		if h == 0 {
			return old, false
		}
		t.path[h] = bStep{p, i}
		p = (*bInner[V])(p).kids[i]
	}
	t.length--
	t.fix()
	return old, true
}

// sharedBefore and sharedAt return what insertAt needs to put key at i.
func (b *block) sharedBefore(i int, key []byte) int {
	if i == 0 {
		return 0
	}
	return min(lcp(b.appendKey(nil, i-1), key), maxShared)
}

func (b *block) sharedAt(i int, key []byte) int {
	if i == b.n {
		return 0
	}
	return min(lcp(b.appendKey(nil, i), key), maxShared)
}

// fix merges or evens out underfull nodes along the path, from the leaf up.
func (t *bTree[V]) fix() {
	var zero V
	for h := 0; ; h++ {
		if h == t.height {
			if root := (*bLeaf[V])(t.root); root.n == 0 && h > 0 {
				t.root = (*bInner[V])(t.root).kids[0]
				t.height--
			}
			return
		}
		parent, ci := (*bInner[V])(t.path[h+1].node), t.path[h+1].i
		if (*bLeaf[V])(parent.kids[ci]).n >= minKeys {
			return
		}
		if ci > 0 {
			ci--
		}
		lp, rp := parent.kids[ci], parent.kids[ci+1]
		left, right := (*bLeaf[V])(lp), (*bLeaf[V])(rp)
		ln, rn := left.n, right.n
		sep := parent.appendKey(t.sep[0][:0], ci)
		sepVal := parent.vals[ci]
		if ln+1+rn <= mergeMax {
			left.insertAt(ln, sep, left.sharedWithLast(sep), 0)
			left.vals[ln] = sepVal
			t.scratch = left.appendBlock(&right.block, t.scratch)
			copy(left.vals[ln+1:], right.vals[:rn])
			if h > 0 {
				copy((*bInner[V])(lp).kids[ln+1:], (*bInner[V])(rp).kids[:rn+1])
			}
			t.sep[0] = sep
			pn := parent.n
			parent.deleteAt(ci)
			copy(parent.vals[ci:], parent.vals[ci+1:pn])
			parent.vals[pn-1] = zero
			copy(parent.kids[ci+1:], parent.kids[ci+2:pn+1])
			parent.kids[pn] = nil
			continue
		}
		next := t.sep[1][:0]
		for move := (ln - rn) / 2; move > 0; move-- {
			ln--
			copy(right.vals[1:], right.vals[:right.n])
			right.vals[0] = sepVal
			if h > 0 {
				li, ri := (*bInner[V])(lp), (*bInner[V])(rp)
				copy(ri.kids[1:], ri.kids[:right.n+1])
				ri.kids[0] = li.kids[ln+1]
				li.kids[ln+1] = nil
			}
			right.insertAt(0, sep, 0, min(lcp(sep, right.key0()), maxShared))
			next = left.appendKey(next[:0], ln)
			sepVal, left.vals[ln] = left.vals[ln], zero
			left.truncate(ln)
			sep, next = next, sep
		}
		for move := (rn - ln) / 2; move > 0; move-- {
			left.vals[left.n] = sepVal
			left.insertAt(left.n, sep, left.sharedWithLast(sep), 0)
			if h > 0 {
				li, ri := (*bInner[V])(lp), (*bInner[V])(rp)
				li.kids[left.n] = ri.kids[0]
				copy(ri.kids[:], ri.kids[1:right.n+1])
				ri.kids[right.n] = nil
			}
			next = append(next[:0], right.key0()...)
			sepVal = right.vals[0]
			right.deleteAt(0)
			copy(right.vals[:], right.vals[1:right.n+1])
			right.vals[right.n] = zero
			sep, next = next, sep
		}
		parent.deleteAt(ci)
		parent.insertAt(ci, sep, parent.sharedBefore(ci, sep), parent.sharedAt(ci, sep))
		parent.vals[ci] = sepVal
		t.sep[0], t.sep[1] = sep, next
		return
	}
}

func (t *bTree[V]) scanValues(yield func(V) bool) {
	if t.root != nil {
		t.walk(t.root, t.height, yield)
	}
}

func (t *bTree[V]) walk(p unsafe.Pointer, h int, yield func(V) bool) bool {
	n := (*bLeaf[V])(p)
	if h == 0 {
		for i := 0; i < n.n; i++ {
			if !yield(n.vals[i]) {
				return false
			}
		}
		return true
	}
	in := (*bInner[V])(p)
	for i := 0; i < n.n; i++ {
		if !t.walk(in.kids[i], h-1, yield) || !yield(n.vals[i]) {
			return false
		}
	}
	return t.walk(in.kids[n.n], h-1, yield)
}

// check verifies every block and that nodes below the root are not
// underfull.
func (t *bTree[V]) check(p unsafe.Pointer, h int) error {
	n := (*bLeaf[V])(p)
	if _, err := n.keys(); err != nil {
		return err
	}
	if p != t.root && n.n < minKeys {
		return fmt.Errorf("height %d: node with %d keys", h, n.n)
	}
	if h > 0 {
		for i := 0; i <= n.n; i++ {
			if err := t.check((*bInner[V])(p).kids[i], h-1); err != nil {
				return err
			}
		}
	}
	return nil
}

// The value layouts must behave as maps do. Values are the keys' indices in
// sorted order, so a scan in order must count up.
func TestValueLayouts(t *testing.T) {
	for name, tr := range map[string]valueTree[int]{
		"leaves": new(Tree[int]), "slab": new(slabTree[int]), "btree": new(bTree[int]),
	} {
		t.Run(name, func(t *testing.T) {
			r := rand.New(rand.NewSource(3))
			const n = 30000
			in := make([]bool, n)
			count := 0
			key := func(i int) []byte { return binary.BigEndian.AppendUint32([]byte("key"), uint32(i)*7) }
			verify := func() {
				t.Helper()
				if bt, ok := tr.(*bTree[int]); ok && bt.root != nil {
					if err := bt.check(bt.root, bt.height); err != nil {
						t.Fatal(err)
					}
				}
				prev, seen := -1, 0
				tr.scanValues(func(v int) bool {
					if v <= prev || !in[v] {
						t.Fatalf("scan gave %d after %d", v, prev)
					}
					prev = v
					seen++
					return true
				})
				if seen != count {
					t.Fatalf("scanned %d of %d", seen, count)
				}
			}
			for _, p := range []int{80, 50, 15} {
				for step := range 60000 {
					i := r.Intn(n)
					if r.Intn(100) < p {
						if _, replaced := tr.Set(key(i), i); replaced != in[i] {
							t.Fatalf("Set(%d) replaced %v", i, replaced)
						}
						if !in[i] {
							in[i] = true
							count++
						}
					} else {
						if v, removed := tr.Delete(key(i)); removed != in[i] || removed && v != i {
							t.Fatalf("Delete(%d) = %d, %v", i, v, removed)
						}
						if in[i] {
							in[i] = false
							count--
						}
					}
					if v, ok := tr.Get(key(i)); ok != in[i] || ok && v != i {
						t.Fatalf("Get(%d) = %d, %v", i, v, ok)
					}
					if step%5000 == 0 {
						verify()
					}
				}
				verify()
			}
			for _, i := range r.Perm(n) {
				tr.Delete(key(i))
				in[i] = false
			}
			count = 0
			verify()
		})
	}
}

// BenchmarkValueLayout compares where values are kept, for values of
// several sizes, under the piece order's keys.
func BenchmarkValueLayout(b *testing.B) {
	keys := benchKeys["pieces64"]()
	slices.SortFunc(keys, bytes.Compare)
	keys = slices.CompactFunc(keys, bytes.Equal)
	benchValueLayout[[1]uint64](b, keys)
	benchValueLayout[[4]uint64](b, keys)
	benchValueLayout[[16]uint64](b, keys)
}

func benchValueLayout[V interface {
	~[1]uint64 | ~[4]uint64 | ~[16]uint64
}](b *testing.B, keys [][]byte) {
	var v V
	n := len(keys)
	order := rand.New(rand.NewSource(4)).Perm(n)
	for _, layout := range []struct {
		name string
		new  func() valueTree[V]
	}{
		{"leaves", func() valueTree[V] { return new(Tree[V]) }},
		{"slab", func() valueTree[V] { return new(slabTree[V]) }},
		{"btree", func() valueTree[V] { return new(bTree[V]) }},
	} {
		name := func(op string) string {
			return fmt.Sprintf("size=%d/op=%s/layout=%s", unsafe.Sizeof(v), op, layout.name)
		}
		full := layout.new()
		for _, i := range order {
			full.Set(keys[i], v)
		}
		b.Run(name("Get"), func(b *testing.B) {
			for i := range b.N {
				full.Get(keys[order[i%n]])
			}
		})
		b.Run(name("Insert"), func(b *testing.B) {
			var t valueTree[V]
			for i := range b.N {
				if i%n == 0 {
					t = layout.new()
				}
				t.Set(keys[order[i%n]], v)
			}
		})
		b.Run(name("DeleteInsert"), func(b *testing.B) {
			for i := range b.N {
				k := keys[order[i%n]]
				full.Delete(k)
				full.Set(k, v)
			}
		})
		b.Run(name("Scan"), func(b *testing.B) {
			var sum uint64
			for range b.N {
				full.scanValues(func(v V) bool {
					sum += v[0]
					return true
				})
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/entry")
		})
	}
}
