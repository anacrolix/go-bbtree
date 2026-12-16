package fcbtree

import "iter"

// Map is an ordered map from K to V, kept in a Tree under each key's
// marshalled bytes.
//
// The map never unmarshals: it keeps each K beside its V in the tree's
// leaves, apart from the key bytes, and iteration hands those back. So V,
// and any part of K that does not affect the order, costs nothing to carry
// and nothing to compare.
//
// A Map is not safe for concurrent use, not even by readers alone: lookups
// marshal into a buffer the map owns.
type Map[K, V any] struct {
	t       Tree[entry[K, V]]
	marshal func(buf []byte, k K) []byte
	buf     []byte
}

type entry[K, V any] struct {
	k K
	v V
}

// NewMap returns an empty map. marshal appends to buf an encoding of k and
// returns the extended slice, as the Append functions of encoding/binary
// do. Keys are ordered as bytes.Compare orders their encodings, and keys
// with equal encodings are the same key.
//
// To make the bytes order as the keys should: write the fields in the order
// they are compared; write integers big-endian, with the sign bit flipped
// if they are signed; invert a field that sorts descending; and end a
// variable-length field that is not last with a byte that cannot occur in
// it.
func NewMap[K, V any](marshal func(buf []byte, k K) []byte) *Map[K, V] {
	return &Map[K, V]{marshal: marshal}
}

func (m *Map[K, V]) key(k K) []byte {
	m.buf = m.marshal(m.buf[:0], k)
	return m.buf
}

// Len returns the number of entries.
func (m *Map[K, V]) Len() int { return m.t.length }

// Get returns the value stored for k.
func (m *Map[K, V]) Get(k K) (v V, ok bool) {
	e, ok := m.t.Get(m.key(k))
	return e.v, ok
}

// Has reports whether k is in the map.
func (m *Map[K, V]) Has(k K) bool {
	_, ok := m.t.Get(m.key(k))
	return ok
}

// Set stores v for k. If k was present, it returns the value replaced, and
// the map keeps the new k.
func (m *Map[K, V]) Set(k K, v V) (old V, replaced bool) {
	e, replaced := m.t.Set(m.key(k), entry[K, V]{k, v})
	return e.v, replaced
}

// Delete removes k and returns the value it had.
func (m *Map[K, V]) Delete(k K) (old V, removed bool) {
	e, removed := m.t.Delete(m.key(k))
	return e.v, removed
}

// Clear removes every entry.
func (m *Map[K, V]) Clear() { m.t.Clear() }

// Min returns the first entry.
func (m *Map[K, V]) Min() (k K, v V, ok bool) {
	if m.t.length == 0 {
		return k, v, false
	}
	e := &m.t.head.vals[0]
	return e.k, e.v, true
}

// Max returns the last entry.
func (m *Map[K, V]) Max() (k K, v V, ok bool) {
	if m.t.length == 0 {
		return k, v, false
	}
	e := &m.t.tail.vals[m.t.tail.n-1]
	return e.k, e.v, true
}

// All returns an iterator over the entries in ascending order. The map
// must not change during the iteration.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		for lf := m.t.head; lf != nil; lf = lf.next {
			for i := 0; i < lf.n; i++ {
				if e := &lf.vals[i]; !yield(e.k, e.v) {
					return
				}
			}
		}
	}
}

// Ascend returns an iterator, like All, over the entries whose keys are not
// less than from.
func (m *Map[K, V]) Ascend(from K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		c := m.t.Cursor()
		if !c.Seek(m.key(from)) {
			return
		}
		lf, i := c.lf, c.i
		for lf != nil {
			for ; i < lf.n; i++ {
				if e := &lf.vals[i]; !yield(e.k, e.v) {
					return
				}
			}
			lf, i = lf.next, 0
		}
	}
}

// Backward returns an iterator, like All, over the entries in descending
// order.
func (m *Map[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		c := m.t.Cursor()
		for ok := c.Last(); ok; ok = c.Prev() {
			if e := c.Value(); !yield(e.k, e.v) {
				return
			}
		}
	}
}

// Descend returns an iterator, like Backward, over the entries whose keys
// are not greater than from.
func (m *Map[K, V]) Descend(from K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		c := m.t.Cursor()
		for ok := c.SeekLE(m.key(from)); ok; ok = c.Prev() {
			if e := c.Value(); !yield(e.k, e.v) {
				return
			}
		}
	}
}
