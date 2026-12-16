package fcbtree

import (
	"encoding/binary"
	"math/bits"
)

const (
	// maxKeys is how many keys a node holds. A node is searched linearly,
	// so it wants to be small; the README has the measurements.
	maxKeys = 32

	// A node below the root with fewer keys than minKeys merges with a
	// sibling if the two hold no more than mergeMax between them, so that
	// the next inserts do not split what was just merged. Fuller pairs
	// share their keys evenly.
	minKeys  = maxKeys / 4
	mergeMax = maxKeys * 3 / 4

	// maxShared is the longest shared prefix a key records. A key that
	// shares more with the one before it stores the rest again.
	maxShared = 255
)

// block is the sorted keys of one node, front coded: each key omits the
// prefix it shares with the key before it.
//
// Key i is the first shared[i] bytes of key i-1 followed by its suffix,
// data[end[i-1]:end[i]]. shared[i] is exactly the length of the longest
// common prefix of keys i-1 and i, or maxShared if that is shorter; the
// search depends on it being exact. Key 0 is whole. first[i] is the first
// byte of suffix i, which every key but an empty key 0 has: a key sorts
// after the one before it, so it has a byte past what they share.
//
// A search reads shared and first, 64 bytes side by side, and reads data
// only for a key that agrees with the probe on its first unshared byte.
type block struct {
	n      int
	data   []byte
	shared [maxKeys]uint8
	first  [maxKeys]uint8
	end    [maxKeys]uint32
}

// lcp returns the length of the longest common prefix of a and b.
func lcp(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for ; i+8 <= n; i += 8 {
		if x := binary.LittleEndian.Uint64(a[i:]) ^ binary.LittleEndian.Uint64(b[i:]); x != 0 {
			return i + bits.TrailingZeros64(x)>>3
		}
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func (b *block) start(i int) int {
	if i == 0 {
		return 0
	}
	return int(b.end[i-1])
}

// key0 returns the first key, which is stored whole, or nil if there is
// none.
func (b *block) key0() []byte {
	if b.n == 0 {
		return nil
	}
	return b.data[:b.end[0]]
}

// search returns the position of the first key that is not less than key,
// and whether that key equals it.
//
// It also returns what an insert at i needs: m, how much of key the key
// before i shares, and t, how much the key at i does, both capped at
// maxShared. m is zero when i is zero, and t is meaningless when i is n or
// the key was found.
//
// The scan keeps m, the length of the prefix the probe shares with the key
// it last passed. The next key shares shared[i] with that same key, and
// that settles most keys without reading them:
//
//   - If it shares more than m, it agrees with the key before it at the
//     byte where the probe was greater, so the probe is greater than it
//     too, and still shares m.
//   - If it shares less, it differs from the key before it, and is
//     greater, at a byte where the probe agrees, so it is greater than the
//     probe. The search ends.
//   - If it shares exactly m, its suffix starts where the probe's unmatched
//     bytes do, and the two are compared, first byte first.
func (b *block) search(key []byte) (i int, found bool, m, t int) {
	n := b.n
	if n == 0 {
		return 0, false, 0, 0
	}
	k0 := b.data[:b.end[0]]
	l := lcp(key, k0)
	if l == len(k0) {
		if l == len(key) {
			return 0, true, 0, 0
		}
	} else if l == len(key) || key[l] < k0[l] {
		return 0, false, 0, min(l, maxShared)
	}
	m = min(l, maxShared)
	for i = 1; i < n; i++ {
		s := int(b.shared[i])
		if s > m {
			continue
		}
		if s < m {
			return i, false, m, s
		}
		// The probe is longer than m: it is greater than a key it shares
		// m bytes with.
		c, p := b.first[i], key[m]
		if p > c {
			continue
		}
		if p < c {
			return i, false, m, m
		}
		suf := b.data[b.end[i-1]+1 : b.end[i]]
		rest := key[m+1:]
		l := lcp(rest, suf)
		if l == len(suf) {
			if l == len(rest) {
				return i, true, m, 0
			}
		} else if l == len(rest) || rest[l] < suf[l] {
			return i, false, m, min(m+1+l, maxShared)
		}
		m = min(m+1+l, maxShared)
	}
	return n, false, m, 0
}

// insertAt inserts key at i, given m and t as search returns them.
//
// The key that was at i comes after the new key, and shares t with it, no
// less than it shared with the key before: its suffix loses bytes off the
// front, or stays as it is. No other key changes.
func (b *block) insertAt(i int, key []byte, m, t int) {
	n := b.n
	suf := key[m:]
	start := b.start(i)
	drop := 0
	if i < n {
		drop = t - int(b.shared[i])
	}
	delta := len(suf) - drop
	old := len(b.data)
	if delta > 0 {
		if cap(b.data)-old < delta {
			grown := make([]byte, old, max(2*cap(b.data), old+delta, 64))
			copy(grown, b.data)
			b.data = grown
		}
		b.data = b.data[:old+delta]
	}
	copy(b.data[start+len(suf):], b.data[start+drop:old])
	copy(b.data[start:], suf)
	b.data = b.data[:old+delta]
	copy(b.shared[i+1:n+1], b.shared[i:n])
	copy(b.first[i+1:n+1], b.first[i:n])
	for j := n; j > i; j-- {
		b.end[j] = uint32(int(b.end[j-1]) + delta)
	}
	e := start + len(suf)
	b.end[i] = uint32(e)
	b.shared[i] = uint8(m)
	if len(suf) > 0 {
		b.first[i] = suf[0]
	}
	if i < n {
		b.shared[i+1] = uint8(t)
		b.first[i+1] = b.data[e]
	}
	b.n = n + 1
}

// insert inserts a key that the block does not hold and returns where.
func (b *block) insert(key []byte) int {
	i, found, m, t := b.search(key)
	if found {
		panic("fcbtree: key is already in the node")
	}
	b.insertAt(i, key, m, t)
	return i
}

// deleteAt removes key i. If the key after it shared more with it than it
// did with the key before, that key takes over the bytes in between.
func (b *block) deleteAt(i int) {
	n := b.n
	start, e := b.start(i), int(b.end[i])
	keep := 0
	if i+1 < n {
		if d := int(b.shared[i+1]) - int(b.shared[i]); d > 0 {
			keep = d
			b.shared[i+1] = b.shared[i]
			b.first[i+1] = b.first[i]
		}
	}
	gone := e - start - keep
	b.data = b.data[:start+keep+copy(b.data[start+keep:], b.data[e:])]
	copy(b.shared[i:], b.shared[i+1:n])
	copy(b.first[i:], b.first[i+1:n])
	for j := i; j < n-1; j++ {
		b.end[j] = uint32(int(b.end[j+1]) - gone)
	}
	b.n = n - 1
}

// appendKey appends the whole of key i to dst. The bytes key i shares are
// found by walking back: each earlier key that shares less than is still
// needed supplies the bytes past what it shares.
func (b *block) appendKey(dst []byte, i int) []byte {
	s := int(b.shared[i])
	suf := b.data[b.start(i):b.end[i]]
	base := len(dst)
	dst = append(dst, make([]byte, s)...)
	dst = append(dst, suf...)
	need := s
	for j := i - 1; need > 0; j-- {
		if sj := int(b.shared[j]); sj < need {
			at := b.start(j)
			copy(dst[base+sj:base+need], b.data[at:at+need-sj])
			need = sj
		}
	}
	return dst
}

// truncate drops every key from k on.
func (b *block) truncate(k int) {
	b.n = k
	b.data = b.data[:b.start(k)]
}

// splitAt moves the keys from k on to right, which is empty. Only key k
// changes: it is the first of its block, so it is stored whole.
func (b *block) splitAt(k int, right *block) {
	n := b.n
	tail := b.data[b.end[k]:]
	// Room for the keys and half as much again; and if it gets few keys,
	// because keys are arriving in order, room for as many bytes as this
	// block came to hold.
	size := int(b.shared[k]) + len(b.data) - b.start(k)
	size += size / 2
	if k > n/2 {
		size = max(size, len(b.data))
	}
	right.data = make([]byte, 0, size)
	right.data = b.appendKey(right.data, k)
	e := len(right.data)
	right.data = append(right.data, tail...)
	delta := e - int(b.end[k])
	right.end[0] = uint32(e)
	right.shared[0] = 0
	if e > 0 {
		right.first[0] = right.data[0]
	}
	copy(right.shared[1:], b.shared[k+1:n])
	copy(right.first[1:], b.first[k+1:n])
	for j := k + 1; j < n; j++ {
		right.end[j-k] = uint32(int(b.end[j]) + delta)
	}
	right.n = n - k
	b.truncate(k)
}

// appendBlock appends right's keys, which all sort after b's. Only right's
// first key changes: it drops what it shares with b's last. scratch is
// overwritten and returned.
func (b *block) appendBlock(right *block, scratch []byte) []byte {
	n, rn := b.n, right.n
	if rn == 0 {
		return scratch
	}
	l := 0
	if n > 0 {
		scratch = b.appendKey(scratch[:0], n-1)
		l = min(lcp(scratch, right.key0()), maxShared)
	}
	delta := len(b.data) - l
	b.data = append(b.data, right.data[l:]...)
	copy(b.shared[n:], right.shared[:rn])
	copy(b.first[n:], right.first[:rn])
	b.shared[n] = uint8(l)
	if int(right.end[0]) > l {
		b.first[n] = right.data[l]
	}
	for j := 0; j < rn; j++ {
		b.end[n+j] = uint32(int(right.end[j]) + delta)
	}
	b.n = n + rn
	return scratch
}

// separator returns the shortest key that sorts after last and no later
// than first, which sorts after last: first, cut off after the first byte
// that tells them apart.
func separator(last, first []byte) []byte {
	return first[:lcp(last, first)+1]
}
