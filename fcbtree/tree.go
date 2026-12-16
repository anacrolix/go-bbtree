package fcbtree

import (
	"bytes"
	"unsafe"
)

// maxHeight bounds the internal levels above the leaves. A node below the
// root has at least minKeys keys, so 16 levels hold more than fit in
// memory.
const maxHeight = 16

// Tree is an ordered map from byte-string keys to values of type V. Keys
// are ordered as bytes.Compare orders them.
//
// The zero Tree is empty and ready to use. Several goroutines may read a
// Tree at once, each with its own cursors and iterators, but not while any
// goroutine changes it.
type Tree[V any] struct {
	// root is a *leaf[V] if height is zero and an *inner otherwise.
	root   unsafe.Pointer
	height int
	length int
	head   *leaf[V]
	tail   *leaf[V]
	// Scratch for changes to the tree's shape. sep alternates by level so
	// that a separator on its way up is not overwritten by the next.
	scratch []byte
	sep     [2][]byte
	// The path of the last change, kept here so that it need not be
	// cleared for every one.
	path [maxHeight + 1]step
}

// leaf holds keys and, beside them, their values. Leaves are linked in
// order.
type leaf[V any] struct {
	block
	prev, next *leaf[V]
	vals       [maxKeys]V
}

// insertVal makes v value i of what were n values.
func (lf *leaf[V]) insertVal(i, n int, v V) {
	copy(lf.vals[i+1:n+1], lf.vals[i:n])
	lf.vals[i] = v
}

// removeVal removes value i of n values and returns it.
func (lf *leaf[V]) removeVal(i, n int) (v V) {
	var zero V
	v = lf.vals[i]
	copy(lf.vals[i:], lf.vals[i+1:n])
	lf.vals[n-1] = zero
	return v
}

// inner holds n separators and n+1 children. Every key under child i is
// less than separator i and no less than separator i-1. A separator need
// not be a key of the tree: it is the shortest that divided two leaves when
// they split.
type inner struct {
	block
	kids [maxKeys + 1]unsafe.Pointer
}

// step is one level of the path from the root to a leaf: a node and the
// child taken.
type step struct {
	node *inner
	i    int
}

// Len returns the number of entries.
func (t *Tree[V]) Len() int { return t.length }

// descend returns the leaf that holds key, or would.
func (t *Tree[V]) descend(key []byte) *leaf[V] {
	p := t.root
	for h := t.height; h > 0; h-- {
		in := (*inner)(p)
		i, found, _, _ := in.search(key)
		if found {
			i++
		}
		p = in.kids[i]
	}
	return (*leaf[V])(p)
}

// descendPath is descend, and fills in path[h] for each level h from the
// tree's height down to 1.
func (t *Tree[V]) descendPath(key []byte, path *[maxHeight + 1]step) *leaf[V] {
	p := t.root
	for h := t.height; h > 0; h-- {
		in := (*inner)(p)
		i, found, _, _ := in.search(key)
		if found {
			i++
		}
		path[h] = step{in, i}
		p = in.kids[i]
	}
	return (*leaf[V])(p)
}

// Get returns the value stored for key.
func (t *Tree[V]) Get(key []byte) (v V, ok bool) {
	if t.root == nil {
		return v, false
	}
	lf := t.descend(key)
	i, found, _, _ := lf.search(key)
	if !found {
		return v, false
	}
	return lf.vals[i], true
}

// Has reports whether key is in the tree.
func (t *Tree[V]) Has(key []byte) bool {
	_, ok := t.Get(key)
	return ok
}

// Set stores v for key. If key was present, it returns the value replaced.
// The tree copies key.
func (t *Tree[V]) Set(key []byte, v V) (old V, replaced bool) {
	if t.root == nil {
		lf := new(leaf[V])
		t.root, t.head, t.tail = unsafe.Pointer(lf), lf, lf
	}
	// A key that belongs in the last leaf, as every key of an ascending
	// run does, skips the descent, unless the leaf is full and its split
	// needs the path.
	lf := t.tail
	if t.height == 0 || lf.n == maxKeys || bytes.Compare(key, lf.key0()) < 0 {
		lf = t.descendPath(key, &t.path)
	}
	i, found, m, s := lf.search(key)
	if found {
		old, lf.vals[i] = lf.vals[i], v
		return old, true
	}
	t.length++
	if lf.n == maxKeys {
		lf, i, m, s = t.splitLeaf(&t.path, lf, i, key)
	}
	lf.insertVal(i, lf.n, v)
	lf.insertAt(i, key, m, s)
	return old, false
}

// splitLeaf splits a full leaf that key is to go in at i, and returns the
// half it goes in now and the result of searching that half.
func (t *Tree[V]) splitLeaf(path *[maxHeight + 1]step, lf *leaf[V], i int, key []byte) (_ *leaf[V], _, m, s int) {
	k := maxKeys / 2
	if i == maxKeys && lf.next == nil {
		// Appending to the tree: leave the leaf nearly full, so that
		// ascending inserts fill leaves instead of halving them.
		k = maxKeys - 1
	}
	right := new(leaf[V])
	copy(right.vals[:], lf.vals[k:])
	clear(lf.vals[k:])
	lf.splitAt(k, &right.block)
	right.prev, right.next = lf, lf.next
	if lf.next != nil {
		lf.next.prev = right
	} else {
		t.tail = right
	}
	lf.next = right

	t.scratch = lf.appendKey(t.scratch[:0], k-1)
	// The separator is part of right's first key, which right keeps as it
	// is until the parents have their copy.
	sep := separator(t.scratch, right.key0())
	goRight := i > k || i == k && bytes.Compare(key, sep) >= 0
	t.insertUp(path, 1, sep, unsafe.Pointer(right))
	if goRight {
		lf = right
	}
	i, _, m, s = lf.search(key)
	return lf, i, m, s
}

// insertChild adds a separator and the child to its right.
func (in *inner) insertChild(sep []byte, right unsafe.Pointer) {
	n := in.n
	i := in.insert(sep)
	copy(in.kids[i+2:n+2], in.kids[i+1:n+1])
	in.kids[i+1] = right
}

// insertUp adds a separator and the node to its right to the node at level
// h of the path, splitting upwards while nodes are full.
func (t *Tree[V]) insertUp(path *[maxHeight + 1]step, h int, sep []byte, right unsafe.Pointer) {
	for ; h <= t.height; h++ {
		in := path[h].node
		if in.n < maxKeys {
			in.insertChild(sep, right)
			return
		}
		// The middle separator moves up, and the node keeps neither it
		// nor a copy.
		k := maxKeys / 2
		up := in.appendKey(t.sep[h&1][:0], k)
		t.sep[h&1] = up
		r := new(inner)
		in.splitAt(k+1, &r.block)
		copy(r.kids[:], in.kids[k+1:])
		clear(in.kids[k+1:])
		in.truncate(k)
		if bytes.Compare(sep, up) < 0 {
			in.insertChild(sep, right)
		} else {
			r.insertChild(sep, right)
		}
		sep, right = up, unsafe.Pointer(r)
	}
	root := new(inner)
	root.kids[0] = t.root
	root.insertChild(sep, right)
	t.root = unsafe.Pointer(root)
	t.height++
}

// Delete removes key and returns the value it had.
func (t *Tree[V]) Delete(key []byte) (old V, removed bool) {
	if t.root == nil {
		return old, false
	}
	lf := t.descendPath(key, &t.path)
	i, found, _, _ := lf.search(key)
	if !found {
		return old, false
	}
	old = lf.removeVal(i, lf.n)
	lf.deleteAt(i)
	t.length--
	if lf.n < minKeys && t.height > 0 {
		t.fixLeaf(&t.path, lf)
	}
	return old, true
}

// removeChild removes separator i and the child to its right.
func (in *inner) removeChild(i int) {
	n := in.n
	in.deleteAt(i)
	copy(in.kids[i+1:], in.kids[i+2:n+1])
	in.kids[n] = nil
}

// replaceKey puts key where separator i was.
func (in *inner) replaceKey(i int, key []byte) {
	in.deleteAt(i)
	if in.insert(key) != i {
		panic("fcbtree: separator out of place")
	}
}

// fixLeaf merges an underfull leaf with a sibling, or evens the two out.
func (t *Tree[V]) fixLeaf(path *[maxHeight + 1]step, lf *leaf[V]) {
	parent, ci := path[1].node, path[1].i
	var left, right *leaf[V]
	if ci > 0 {
		left, right = (*leaf[V])(parent.kids[ci-1]), lf
		ci--
	} else {
		left, right = lf, (*leaf[V])(parent.kids[1])
	}
	ln, rn := left.n, right.n
	if ln+rn <= mergeMax {
		t.scratch = left.appendBlock(&right.block, t.scratch)
		copy(left.vals[ln:], right.vals[:rn])
		left.next = right.next
		if right.next != nil {
			right.next.prev = left
		} else {
			t.tail = left
		}
		parent.removeChild(ci)
		t.fixInner(path, 1)
		return
	}
	for move := (ln - rn) / 2; move > 0; move-- {
		// The last of left becomes the first of right.
		ln--
		t.scratch = left.appendKey(t.scratch[:0], ln)
		right.insertVal(0, right.n, left.removeVal(ln, ln+1))
		right.insertAt(0, t.scratch, 0, min(lcp(t.scratch, right.key0()), maxShared))
		left.truncate(ln)
	}
	for move := (rn - ln) / 2; move > 0; move-- {
		// The first of right becomes the last of left.
		left.insertVal(left.n, left.n, right.removeVal(0, right.n))
		left.insertAt(left.n, right.key0(), left.sharedWithLast(right.key0()), 0)
		right.deleteAt(0)
	}
	t.scratch = left.appendKey(t.scratch[:0], left.n-1)
	parent.replaceKey(ci, separator(t.scratch, right.key0()))
}

// fixInner does for the node at level h of the path, which may be
// underfull, what fixLeaf does for a leaf. The separator between two inner
// nodes is in their parent: a merge brings it down between them, and
// evening out passes keys through it.
func (t *Tree[V]) fixInner(path *[maxHeight + 1]step, h int) {
	for ; ; h++ {
		in := path[h].node
		if h == t.height {
			if in.n == 0 {
				t.root = in.kids[0]
				t.height--
			}
			return
		}
		if in.n >= minKeys {
			return
		}
		parent, ci := path[h+1].node, path[h+1].i
		var left, right *inner
		if ci > 0 {
			left, right = (*inner)(parent.kids[ci-1]), in
			ci--
		} else {
			left, right = in, (*inner)(parent.kids[1])
		}
		ln, rn := left.n, right.n
		sep := parent.appendKey(t.sep[0][:0], ci)
		if ln+1+rn <= mergeMax {
			left.insertAt(ln, sep, left.sharedWithLast(sep), 0)
			t.scratch = left.appendBlock(&right.block, t.scratch)
			copy(left.kids[ln+1:], right.kids[:rn+1])
			t.sep[0] = sep
			parent.removeChild(ci)
			continue
		}
		next := t.sep[1][:0]
		for move := (ln - rn) / 2; move > 0; move-- {
			// The separator comes down to the front of right, with
			// left's last child, and left's last key goes up.
			ln--
			right.insertAt(0, sep, 0, min(lcp(sep, right.key0()), maxShared))
			copy(right.kids[1:], right.kids[:right.n])
			right.kids[0] = left.kids[ln+1]
			left.kids[ln+1] = nil
			next = left.appendKey(next[:0], ln)
			left.truncate(ln)
			sep, next = next, sep
		}
		for move := (rn - ln) / 2; move > 0; move-- {
			// The separator comes down to the end of left, with right's
			// first child, and right's first key goes up.
			left.insertAt(left.n, sep, left.sharedWithLast(sep), 0)
			left.kids[left.n] = right.kids[0]
			next = append(next[:0], right.key0()...)
			right.deleteAt(0)
			copy(right.kids[:], right.kids[1:right.n+2])
			right.kids[right.n+1] = nil
			sep, next = next, sep
		}
		parent.replaceKey(ci, sep)
		t.sep[0], t.sep[1] = sep, next
		return
	}
}

// sharedWithLast returns how much key, which sorts after every key in the
// block, shares with the last of them, capped at maxShared.
func (b *block) sharedWithLast(key []byte) int {
	_, _, m, _ := b.search(key)
	return m
}

// Clear removes every entry.
func (t *Tree[V]) Clear() {
	*t = Tree[V]{}
}
