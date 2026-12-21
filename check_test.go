package bbtree

import (
	"fmt"
	"unsafe"
)

// check verifies every invariant of the map's tree and returns the first
// violation found.
func (m *Map[K, V]) check() error {
	if m.t16 != nil {
		return m.t16.check()
	}
	return m.t64.check()
}

func (t *tree[K, V, L, I]) check() error {
	if t.root == nil {
		if t.length != 0 || t.height != 0 && false {
			return fmt.Errorf("empty tree has length %d", t.length)
		}
		return nil
	}
	if t.spLen > maxPrefix {
		return fmt.Errorf("shared prefix of %d bytes", t.spLen)
	}
	count, err := t.checkNode(t.root, t.height, nil, nil, true, true)
	if err != nil {
		return err
	}
	if count != t.length {
		return fmt.Errorf("tree holds %d entries, length says %d", count, t.length)
	}
	if t.last != nil {
		p := t.root
		for d := t.height; d > 0; d-- {
			in := t.inodeOf(p)
			p = in.kids[in.n]
		}
		if t.leafOf(p) != t.last {
			return fmt.Errorf("the remembered last leaf is not the rightmost leaf")
		}
		if t.last.owner != t.own {
			return fmt.Errorf("the remembered last leaf is not the tree's own")
		}
	}
	return nil
}

// checkKey verifies one key of a node against the node's fences and prefix.
func (t *tree[K, V, L, I]) checkKey(k, lo, hi, first *K, plen uint8, inl, want uint64, what string) error {
	p := t.c.probe(k)
	if n, _ := t.sharedWith(&p); n < t.spLen {
		return fmt.Errorf("%s %v lacks the shared prefix (%d of %d bytes)", what, *k, n, t.spLen)
	}
	if lo != nil && t.c.compare(&p, lo) < 0 {
		return fmt.Errorf("%s %v is below its lower fence %v", what, *k, *lo)
	}
	if hi != nil && t.c.compare(&p, hi) >= 0 {
		return fmt.Errorf("%s %v is not below its upper fence %v", what, *k, *hi)
	}
	if got := t.c.commonPrefix(first, k); got < int(plen) {
		return fmt.Errorf("%s %v shares %d bytes with its node's first, prefix is %d", what, *k, got, plen)
	}
	if inl != want {
		return fmt.Errorf("%s %v has inline key %x, want %x", what, *k, inl, want)
	}
	return nil
}

func (t *tree[K, V, L, I]) checkPrefix(lo, hi *K, plen uint8, what string) error {
	// Every key between the fences must share the prefix, so it can be no
	// longer than what the fences share.
	if want := t.prefixFor(lo, hi); plen > want {
		return fmt.Errorf("%s has prefix %d, its fences allow %d", what, plen, want)
	}
	return nil
}

// A node the tree owns must hang from one it owns, or the tree could change
// it in place while a copy of its parent, in another tree, still shares it.
func (t *tree[K, V, L, I]) checkNode(p unsafe.Pointer, height int, lo, hi *K, root, parentOwned bool) (int, error) {
	if height == 0 {
		lf := t.leafOf(p)
		n := int(lf.n)
		if lf.owner == t.own && !parentOwned {
			return 0, fmt.Errorf("the tree owns a leaf but not its parent")
		}
		if n == 0 || n > leafCap || !root && n < minLeaf {
			return 0, fmt.Errorf("leaf holds %d entries", n)
		}
		if err := t.checkPrefix(lo, hi, lf.plen, "leaf"); err != nil {
			return 0, err
		}
		for i := 0; i < n; i++ {
			k := &lf.ents[i].k
			if err := t.checkKey(k, lo, hi, &lf.ents[0].k, lf.plen, uint64(lf.inl[i]), uint64(t.leafInlineOfKey(k, lf.plen)), "key"); err != nil {
				return 0, err
			}
			if i > 0 {
				prev := t.c.probe(&lf.ents[i-1].k)
				if t.c.compare(&prev, k) >= 0 {
					return 0, fmt.Errorf("leaf keys out of order: %v, %v", lf.ents[i-1].k, *k)
				}
				if lf.inl[i-1] > lf.inl[i] {
					return 0, fmt.Errorf("leaf inline keys out of order at %d", i)
				}
			}
		}
		for i := n; i < leafCap; i++ {
			if lf.inl[i] != ^L(0) {
				return 0, fmt.Errorf("leaf slot %d past its %d entries is not padded", i, n)
			}
		}
		return n, nil
	}
	in := t.inodeOf(p)
	n := int(in.n)
	if in.owner == t.own && !parentOwned {
		return 0, fmt.Errorf("the tree owns an internal node but not its parent")
	}
	if n > nodeCap || root && n < 1 || !root && n < minNode {
		return 0, fmt.Errorf("internal node holds %d separators", n)
	}
	if err := t.checkPrefix(lo, hi, in.plen, "internal node"); err != nil {
		return 0, err
	}
	for i := 0; i < n; i++ {
		k := &in.seps[i]
		// A separator may equal its node's lower fence only if it is not a
		// key any more; it is always above it otherwise. Check it as a key
		// strictly inside the fences on the upper side.
		if err := t.checkKey(k, lo, hi, &in.seps[0], in.plen, uint64(in.inl[i]), uint64(t.nodeInlineOfKey(k, in.plen)), "separator"); err != nil {
			return 0, err
		}
		if i > 0 {
			prev := t.c.probe(&in.seps[i-1])
			if t.c.compare(&prev, k) >= 0 {
				return 0, fmt.Errorf("separators out of order: %v, %v", in.seps[i-1], *k)
			}
		}
	}
	for i := n; i < nodeCap; i++ {
		if in.inl[i] != ^I(0) {
			return 0, fmt.Errorf("internal slot %d past its %d separators is not padded", i, n)
		}
	}
	total := 0
	for i := 0; i <= n; i++ {
		clo, chi := lo, hi
		if i > 0 {
			clo = &in.seps[i-1]
		}
		if i < n {
			chi = &in.seps[i]
		}
		if in.kids[i] == nil {
			return 0, fmt.Errorf("internal node lacks child %d of %d", i, n+1)
		}
		c, err := t.checkNode(in.kids[i], height-1, clo, chi, false, in.owner == t.own)
		if err != nil {
			return 0, err
		}
		total += c
	}
	return total, nil
}
