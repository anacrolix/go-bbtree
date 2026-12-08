package bbtree

import (
	"math/bits"
	"unsafe"
)

const (
	// leafCap and nodeCap are how many entries a leaf and how many
	// separators an internal node hold. bbtree sizes each node kind per key
	// and value type at compile time; Go cannot size an array from a type
	// parameter, so the port fixes them. 48 two-byte inline keys are 96
	// bytes, a cache line and a half.
	slots   = 48
	leafCap = slots
	nodeCap = slots

	// A node below the root holds at least an eighth of its capacity.
	minLeaf = leafCap / 8
	minNode = nodeCap / 8

	// An underfull node merges with a sibling when the two hold no more
	// than this between them: three quarters of a node, so that the next
	// inserts do not split what was just merged. Fuller pairs share their
	// entries evenly instead.
	mergeMax = slots * 3 / 4

	// maxDepth bounds the internal levels above the leaves. With at least
	// minNode+1 children a node, 24 levels hold more entries than fit in
	// memory.
	maxDepth = 24
)

// word is the type of a node's inline keys: the leading bytes of a window of
// a key's encoding.
type word interface {
	~uint16 | ~uint32 | ~uint64
}

// owner marks the nodes one tree may change. A tree has an owner and so
// does every node, the owner of the tree that made it. Cloning a tree gives
// the tree and its clone new owners, so that every node they then share
// belongs to neither: a tree copies such a node before it changes it, and
// the copy is its own.
//
// It has a size so that every owner has an address of its own.
type owner struct{ _ byte }

type entry[K, V any] struct {
	k K
	v V
}

// leaf is a leaf node. Its inline keys are a dense array, searched first;
// each key sits beside its value, so that the entry a search ends at is one
// read.
//
// Inline key i is the window of key i's encoding that follows the node's
// prefix, the first plen bytes, which every key in the node shares, and so
// does every key a search can bring here. Slots past n hold the largest
// word.
type leaf[K, V any, W word] struct {
	owner *owner
	n     uint16
	plen  uint8
	inl   [leafCap]W
	ents  [leafCap]entry[K, V]
}

// inode is an internal node: n separators and n+1 children. Separator i is
// greater than every key under child i, and no greater than any key under
// child i+1.
//
// A search reads the inline keys and a child pointer. It reads a
// separator's key only when inline keys tie. bbtree keeps those keys out of
// its internal nodes altogether, as the heads of leaves; the port keeps
// them here, after everything a search normally reads.
type inode[K, V any, W word] struct {
	owner *owner
	n     uint16
	plen  uint8
	inl   [nodeCap]W
	kids  [nodeCap + 1]unsafe.Pointer
	seps  [nodeCap]K
}

// less is 1 if x < w and 0 otherwise, without a branch: the subtraction
// borrows exactly when x is the smaller.
func less[W word](x, w W) int {
	_, borrow := bits.Sub64(uint64(x), uint64(w), 0)
	return int(borrow)
}

// search returns how many of a node's inline keys are less than w, which is
// the position of the first that is not. It reads no count: slots past a
// node's keys hold the largest word, which is less than nothing.
//
// A descent cannot start on the next node until this returns, so what
// matters is how long the answer takes, not how much work it is. bbtree
// compares every slot at once with SIMD and counts the results; so does
// this, for two-byte inline keys where there is assembly for it (search16).
// Elsewhere it is three rounds of three compares that do not wait for one
// another, each round cutting the slots left to a quarter.
func search[W word](a *[slots]W, w W) int {
	if unsafe.Sizeof(w) == 2 {
		return search16((*[slots]uint16)(unsafe.Pointer(a)), uint16(w))
	}
	return searchRounds(a, w)
}

func searchRounds[W word](a *[slots]W, w W) int {
	i := 12 * (less(a[11], w) + less(a[23], w) + less(a[35], w))
	i += 3 * (less(a[i+2], w) + less(a[i+5], w) + less(a[i+8], w))
	return i + less(a[i], w) + less(a[i+1], w) + less(a[i+2], w)
}

// runEnd returns the end of the run of words equal to w that starts at lo,
// within the first n words of a.
func runEnd[W word](a []W, lo, n int, w W) int {
	hi := lo + 1
	if hi == n || a[hi] != w {
		return hi
	}
	// A longer run: find its end by binary search.
	i, m := hi, n-hi
	for m > 0 {
		half := m >> 1
		if a[i+half] == w {
			i += half + 1
			m -= half + 1
		} else {
			m = half
		}
	}
	return i
}
