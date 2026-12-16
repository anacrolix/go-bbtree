package fcbtree

import "iter"

// Cursor is a position in a Tree. The zero Cursor is not usable: get one
// from Tree.Cursor. A cursor is invalid after the tree changes, until it is
// positioned again.
type Cursor[V any] struct {
	t  *Tree[V]
	lf *leaf[V]
	i  int
	// key holds key at of lf, if at is not negative.
	key []byte
	at  int
}

// Cursor returns a cursor that is not on an entry yet.
func (t *Tree[V]) Cursor() Cursor[V] {
	return Cursor[V]{t: t, at: -1}
}

func (c *Cursor[V]) set(lf *leaf[V], i int) bool {
	if lf != nil && lf.n == 0 {
		// Only the root of an empty tree is an empty leaf.
		lf = nil
	}
	c.lf, c.i, c.at = lf, i, -1
	return lf != nil
}

// Valid reports whether the cursor is on an entry.
func (c *Cursor[V]) Valid() bool { return c.lf != nil }

// First moves to the first entry and reports whether there is one.
func (c *Cursor[V]) First() bool { return c.set(c.t.head, 0) }

// Last moves to the last entry and reports whether there is one.
func (c *Cursor[V]) Last() bool {
	lf := c.t.tail
	if lf == nil {
		return c.set(nil, 0)
	}
	return c.set(lf, lf.n-1)
}

// Seek moves to the first entry whose key is not less than key, and reports
// whether there is one.
func (c *Cursor[V]) Seek(key []byte) bool {
	_, ok := c.seek(key)
	return ok
}

func (c *Cursor[V]) seek(key []byte) (found, ok bool) {
	if c.t.root == nil {
		return false, c.set(nil, 0)
	}
	lf := c.t.descend(key)
	i, found, _, _ := lf.search(key)
	if i == lf.n {
		return false, c.set(lf.next, 0)
	}
	return found, c.set(lf, i)
}

// SeekLE moves to the last entry whose key is not greater than key, and
// reports whether there is one.
func (c *Cursor[V]) SeekLE(key []byte) bool {
	found, ok := c.seek(key)
	if found {
		return true
	}
	if !ok {
		return c.Last()
	}
	return c.Prev()
}

// Next moves to the next entry and reports whether there is one.
func (c *Cursor[V]) Next() bool {
	if c.lf == nil {
		return false
	}
	c.i++
	if c.i == c.lf.n {
		return c.set(c.lf.next, 0)
	}
	return true
}

// Prev moves to the previous entry and reports whether there is one.
func (c *Cursor[V]) Prev() bool {
	if c.lf == nil {
		return false
	}
	c.i--
	if c.i < 0 {
		lf := c.lf.prev
		if lf == nil {
			return c.set(nil, 0)
		}
		return c.set(lf, lf.n-1)
	}
	return true
}

// Key returns the key of the cursor's entry. The slice is the cursor's own,
// and is overwritten by the next call after the cursor moves.
//
// Stepping forwards and reading every key is cheap: each key is rebuilt
// from the one before it by copying only the bytes it does not share.
func (c *Cursor[V]) Key() []byte {
	lf, i := c.lf, c.i
	if c.at == i {
		return c.key
	}
	if i > 0 && c.at == i-1 {
		c.key = append(c.key[:lf.shared[i]], lf.data[lf.end[i-1]:lf.end[i]]...)
	} else {
		c.key = lf.appendKey(c.key[:0], i)
	}
	c.at = i
	return c.key
}

// Value returns the value of the cursor's entry.
func (c *Cursor[V]) Value() V { return c.lf.vals[c.i] }

// SetValue replaces the value of the cursor's entry.
func (c *Cursor[V]) SetValue(v V) { c.lf.vals[c.i] = v }

// All returns an iterator over the entries in ascending order of key. The
// key slice is overwritten at each step. The tree must not change during
// the iteration.
func (t *Tree[V]) All() iter.Seq2[[]byte, V] {
	return func(yield func([]byte, V) bool) {
		var key []byte
		for lf := t.head; lf != nil; lf = lf.next {
			at := 0
			for i := 0; i < lf.n; i++ {
				e := int(lf.end[i])
				key = append(key[:lf.shared[i]], lf.data[at:e]...)
				at = e
				if !yield(key, lf.vals[i]) {
					return
				}
			}
		}
	}
}

// Values returns an iterator over the values in ascending order of key. It
// reads no keys, so it is the fastest way through the tree.
func (t *Tree[V]) Values() iter.Seq[V] {
	return func(yield func(V) bool) {
		for lf := t.head; lf != nil; lf = lf.next {
			for i := 0; i < lf.n; i++ {
				if !yield(lf.vals[i]) {
					return
				}
			}
		}
	}
}

// Ascend returns an iterator, like All, over the entries whose keys are not
// less than from.
func (t *Tree[V]) Ascend(from []byte) iter.Seq2[[]byte, V] {
	return func(yield func([]byte, V) bool) {
		c := t.Cursor()
		for ok := c.Seek(from); ok; ok = c.Next() {
			if !yield(c.Key(), c.Value()) {
				return
			}
		}
	}
}

// Backward returns an iterator, like All, over the entries in descending
// order of key.
func (t *Tree[V]) Backward() iter.Seq2[[]byte, V] {
	return func(yield func([]byte, V) bool) {
		c := t.Cursor()
		for ok := c.Last(); ok; ok = c.Prev() {
			if !yield(c.Key(), c.Value()) {
				return
			}
		}
	}
}

// Descend returns an iterator, like Backward, over the entries whose keys
// are not greater than from.
func (t *Tree[V]) Descend(from []byte) iter.Seq2[[]byte, V] {
	return func(yield func([]byte, V) bool) {
		c := t.Cursor()
		for ok := c.SeekLE(from); ok; ok = c.Prev() {
			if !yield(c.Key(), c.Value()) {
				return
			}
		}
	}
}
