package fcbtree

import (
	"bytes"
	"fmt"
	"unsafe"
)

// keys decodes a block front to back and checks its encoding.
func (b *block) keys() (keys [][]byte, err error) {
	var prev []byte
	at := 0
	for i := 0; i < b.n; i++ {
		e := int(b.end[i])
		s := int(b.shared[i])
		if e < at || e > len(b.data) || s > len(prev) {
			return nil, fmt.Errorf("key %d: shared %d of %d, suffix %d:%d of %d", i, s, len(prev), at, e, len(b.data))
		}
		key := append(prev[:s:s], b.data[at:e]...)
		if i > 0 {
			if bytes.Compare(prev, key) >= 0 {
				return nil, fmt.Errorf("key %d %q does not sort after %q", i, key, prev)
			}
			if want := min(lcp(prev, key), maxShared); s != want {
				return nil, fmt.Errorf("key %d shares %d, recorded %d", i, want, s)
			}
		} else if s != 0 {
			return nil, fmt.Errorf("key 0 shares %d", s)
		}
		if e > at && b.first[i] != b.data[at] {
			return nil, fmt.Errorf("key %d: first byte %d, recorded %d", i, b.data[at], b.first[i])
		}
		if got := b.appendKey(nil, i); !bytes.Equal(got, key) {
			return nil, fmt.Errorf("key %d: appendKey %q, want %q", i, got, key)
		}
		keys = append(keys, key)
		prev, at = key, e
	}
	if at != len(b.data) {
		return nil, fmt.Errorf("%d bytes of data, keys end at %d", len(b.data), at)
	}
	return keys, nil
}

// check verifies the tree's invariants.
func (t *Tree[V]) check() error {
	if t.root == nil {
		if t.length != 0 || t.head != nil || t.tail != nil {
			return fmt.Errorf("no root, but length %d", t.length)
		}
		return nil
	}
	var leaves []*leaf[V]
	count := 0
	var walk func(p unsafe.Pointer, h int, lo, hi []byte) error
	walk = func(p unsafe.Pointer, h int, lo, hi []byte) error {
		b := (*block)(p)
		keys, err := b.keys()
		if err != nil {
			return fmt.Errorf("height %d: %w", h, err)
		}
		for _, k := range keys {
			if lo != nil && bytes.Compare(k, lo) < 0 || hi != nil && bytes.Compare(k, hi) >= 0 {
				return fmt.Errorf("height %d: key %q outside %q..%q", h, k, lo, hi)
			}
		}
		if p != t.root && (b.n == 0 || h > 0 && b.n < minKeys) {
			return fmt.Errorf("height %d: node with %d keys", h, b.n)
		}
		if h == 0 {
			lf := (*leaf[V])(p)
			leaves = append(leaves, lf)
			count += lf.n
			return nil
		}
		in := (*inner)(p)
		if in.n == 0 {
			return fmt.Errorf("height %d: inner node with no keys", h)
		}
		for i := 0; i <= maxKeys; i++ {
			if (in.kids[i] != nil) != (i <= in.n) {
				return fmt.Errorf("height %d: child %d of %d keys is %v", h, i, in.n, in.kids[i])
			}
		}
		for i := 0; i <= in.n; i++ {
			clo, chi := lo, hi
			if i > 0 {
				clo = keys[i-1]
			}
			if i < in.n {
				chi = keys[i]
			}
			if err := walk(in.kids[i], h-1, clo, chi); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(t.root, t.height, nil, nil); err != nil {
		return err
	}
	if count != t.length {
		return fmt.Errorf("%d keys in leaves, length %d", count, t.length)
	}
	if t.head != leaves[0] || t.tail != leaves[len(leaves)-1] {
		return fmt.Errorf("head or tail is not the first or last leaf")
	}
	for i, lf := range leaves {
		var prev, next *leaf[V]
		if i > 0 {
			prev = leaves[i-1]
		}
		if i+1 < len(leaves) {
			next = leaves[i+1]
		}
		if lf.prev != prev || lf.next != next {
			return fmt.Errorf("leaf %d is linked wrongly", i)
		}
	}
	return nil
}
