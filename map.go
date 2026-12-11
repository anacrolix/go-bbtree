// Package bbtree is an ordered map: a Go port of the single-threaded map of
// bbtree, a Rust B-tree by Xiangpeng Hao
// (https://github.com/XiangpengHao/bbtree).
//
// It is a B+-tree of small nodes. Each node keeps a dense array of inline
// keys, a few bytes of every key taken past the prefix the node's keys
// share, and a search reads those before it reads any key. Integer and
// float keys get two-byte inline keys; string keys get eight bytes in
// leaves and four in internal nodes.
//
// A Map is not safe for concurrent use, and its zero value is not usable:
// make one with New, NewFunc or NewInline.
package bbtree

import (
	"cmp"
	"iter"
)

// Map is an ordered map from K to V.
type Map[K, V any] struct {
	// Exactly one of these is set, by the widths of the key type's inline
	// keys: two bytes in every node, or eight in leaves and four in
	// internal nodes.
	t16 *tree[K, V, uint16, uint16]
	t64 *tree[K, V, uint64, uint32]
}

// New returns an empty map whose keys are ordered as cmp.Compare orders
// them.
func New[K cmp.Ordered, V any]() *Map[K, V] {
	c := orderedCodec[K]()
	if c.class == classString {
		return &Map[K, V]{t64: newTree[K, V, uint64, uint32](c)}
	}
	return &Map[K, V]{t16: newTree[K, V, uint16, uint16](c)}
}

// NewFunc returns an empty map whose keys are ordered by compare, which
// must return a negative number, zero or a positive number as *a sorts
// before, with or after *b. Such a map has no inline keys: every search
// compares keys with compare. See NewInline.
//
// compare takes pointers so that large keys, such as structs, aren't copied
// for each comparison. It must not keep them or change the keys.
func NewFunc[K, V any](compare func(a, b *K) int) *Map[K, V] {
	return &Map[K, V]{t16: newTree[K, V, uint16, uint16](codec[K]{class: classFunc, cmp: compare})}
}

// NewInline returns an empty map whose keys are ordered by compare and
// have inline keys taken from window.
//
// window(k, offset) must return bytes offset..offset+8, big-endian, of an
// encoding of *k: a string of bytes, zero past its end, such that whenever
// the encodings of two keys differ, they order as compare orders the keys.
// Keys with equal encodings are ordered by compare alone. For a key that is
// two uint32 fields compared in turn, the encoding is the eight bytes of
// both, big-endian.
//
// A window function that breaks this contract makes the map give wrong
// answers or panic. Like compare, window must not keep k or change it.
func NewInline[K, V any](compare func(a, b *K) int, window func(k *K, offset int) uint64) *Map[K, V] {
	return &Map[K, V]{t64: newTree[K, V, uint64, uint32](codec[K]{class: classFunc, cmp: compare, win: window})}
}

// Len returns the number of entries.
func (m *Map[K, V]) Len() int {
	if m.t16 != nil {
		return m.t16.length
	}
	return m.t64.length
}

// Get returns the value stored for k.
func (m *Map[K, V]) Get(k K) (v V, ok bool) {
	if m.t16 != nil {
		return m.t16.get(&k)
	}
	return m.t64.get(&k)
}

// Has reports whether k is in the map.
func (m *Map[K, V]) Has(k K) bool {
	_, ok := m.Get(k)
	return ok
}

// Set stores v for k. If k was present, it returns the value replaced; the
// map keeps the key it already had.
func (m *Map[K, V]) Set(k K, v V) (old V, replaced bool) {
	if m.t16 != nil {
		return m.t16.set(&k, v)
	}
	return m.t64.set(&k, v)
}

// Delete removes k and returns the value it had.
func (m *Map[K, V]) Delete(k K) (old V, removed bool) {
	if m.t16 != nil {
		return m.t16.delete(&k)
	}
	return m.t64.delete(&k)
}

// Clone returns a map with the same entries, in constant time. The two
// share their nodes: each copies a node the first time it changes it, so
// the first changes after a clone cost more than later ones, and neither
// map sees the other's.
//
// A map and its clones may each be used from a different goroutine at the
// same time, as long as no single map is, and Clone itself counts as a
// change to the map it is called on.
func (m *Map[K, V]) Clone() *Map[K, V] {
	if m.t16 != nil {
		return &Map[K, V]{t16: m.t16.clone()}
	}
	return &Map[K, V]{t64: m.t64.clone()}
}

// Clear removes every entry.
func (m *Map[K, V]) Clear() {
	if m.t16 != nil {
		m.t16.clear()
		return
	}
	m.t64.clear()
}

// Min returns the entry with the smallest key.
func (m *Map[K, V]) Min() (k K, v V, ok bool) {
	it := m.Iter()
	if !it.First() {
		return k, v, false
	}
	return it.Key(), it.Value(), true
}

// Max returns the entry with the largest key.
func (m *Map[K, V]) Max() (k K, v V, ok bool) {
	it := m.Iter()
	if !it.Last() {
		return k, v, false
	}
	return it.Key(), it.Value(), true
}

// Iter returns an iterator over the map, not yet at any entry. An iterator
// must not be used after the map is next changed, until it is positioned
// again.
func (m *Map[K, V]) Iter() Iter[K, V] {
	if m.t16 != nil {
		return Iter[K, V]{c16: &cursor[K, V, uint16, uint16]{t: m.t16}}
	}
	return Iter[K, V]{c64: &cursor[K, V, uint64, uint32]{t: m.t64}}
}

// All returns the entries in ascending key order. The map must not be
// changed while it is being ranged over.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.t16 != nil {
			c := cursor[K, V, uint16, uint16]{t: m.t16}
			c.first()
			c.forward(yield)
			return
		}
		c := cursor[K, V, uint64, uint32]{t: m.t64}
		c.first()
		c.forward(yield)
	}
}

// Backward returns the entries in descending key order.
func (m *Map[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.t16 != nil {
			c := cursor[K, V, uint16, uint16]{t: m.t16}
			c.last()
			c.backward(yield)
			return
		}
		c := cursor[K, V, uint64, uint32]{t: m.t64}
		c.last()
		c.backward(yield)
	}
}

// Ascend returns, in ascending order, the entries whose keys are not less
// than from.
func (m *Map[K, V]) Ascend(from K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.t16 != nil {
			c := cursor[K, V, uint16, uint16]{t: m.t16}
			c.seek(&from)
			c.forward(yield)
			return
		}
		c := cursor[K, V, uint64, uint32]{t: m.t64}
		c.seek(&from)
		c.forward(yield)
	}
}

// Descend returns, in descending order, the entries whose keys are not
// greater than from.
func (m *Map[K, V]) Descend(from K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.t16 != nil {
			c := cursor[K, V, uint16, uint16]{t: m.t16}
			c.seekBefore(&from, true)
			c.backward(yield)
			return
		}
		c := cursor[K, V, uint64, uint32]{t: m.t64}
		c.seekBefore(&from, true)
		c.backward(yield)
	}
}

// Iter is a position in a Map that can move in both directions. Its
// positioning methods report whether it is then at an entry; Next and Prev
// may be called only when it is.
type Iter[K, V any] struct {
	c16 *cursor[K, V, uint16, uint16]
	c64 *cursor[K, V, uint64, uint32]
}

// Valid reports whether the iterator is at an entry.
func (it *Iter[K, V]) Valid() bool {
	if it.c16 != nil {
		return it.c16.valid()
	}
	return it.c64.valid()
}

// First moves to the entry with the smallest key.
func (it *Iter[K, V]) First() bool {
	if it.c16 != nil {
		it.c16.first()
		return it.c16.valid()
	}
	it.c64.first()
	return it.c64.valid()
}

// Last moves to the entry with the largest key.
func (it *Iter[K, V]) Last() bool {
	if it.c16 != nil {
		it.c16.last()
		return it.c16.valid()
	}
	it.c64.last()
	return it.c64.valid()
}

// Seek moves to the first entry whose key is not less than k.
func (it *Iter[K, V]) Seek(k K) bool {
	if it.c16 != nil {
		it.c16.seek(&k)
		return it.c16.valid()
	}
	it.c64.seek(&k)
	return it.c64.valid()
}

// SeekLT moves to the last entry whose key is less than k.
func (it *Iter[K, V]) SeekLT(k K) bool {
	if it.c16 != nil {
		it.c16.seekBefore(&k, false)
		return it.c16.valid()
	}
	it.c64.seekBefore(&k, false)
	return it.c64.valid()
}

// SeekLE moves to the last entry whose key is not greater than k.
func (it *Iter[K, V]) SeekLE(k K) bool {
	if it.c16 != nil {
		it.c16.seekBefore(&k, true)
		return it.c16.valid()
	}
	it.c64.seekBefore(&k, true)
	return it.c64.valid()
}

// Next moves to the entry after this one.
func (it *Iter[K, V]) Next() bool {
	if it.c16 != nil {
		it.c16.next()
		return it.c16.valid()
	}
	it.c64.next()
	return it.c64.valid()
}

// Prev moves to the entry before this one.
func (it *Iter[K, V]) Prev() bool {
	if it.c16 != nil {
		it.c16.prev()
		return it.c16.valid()
	}
	it.c64.prev()
	return it.c64.valid()
}

// Key returns the key of the entry the iterator is at.
func (it *Iter[K, V]) Key() K {
	if it.c16 != nil {
		return it.c16.entry().k
	}
	return it.c64.entry().k
}

// Value returns the value of the entry the iterator is at.
func (it *Iter[K, V]) Value() V {
	if it.c16 != nil {
		return it.c16.entry().v
	}
	return it.c64.entry().v
}
