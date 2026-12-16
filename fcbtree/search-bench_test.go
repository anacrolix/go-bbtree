package fcbtree

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// These benchmarks compare ways to lay out and search the keys of one node.
// They are how the node layout in block.go was chosen; see the README.
//
// Each takes sorted keys cut into nodes of n consecutive keys, as the
// leaves of a tree would hold them, and looks up keys that are present.
// There are few enough nodes to stay in cache, so that what is measured is
// the search and not the memory.

// benchKeys are sorted key sets shaped like real ones.
var benchKeys = map[string]func() [][]byte{
	// anacrolix/torrent's piece request order: priority, partial,
	// availability, piece index, infohash. One torrent.
	"pieces": func() [][]byte {
		r := rand.New(rand.NewSource(1))
		var keys [][]byte
		for i := range 8192 {
			k := []byte{^byte(r.Intn(2)), byte(r.Intn(2))}
			k = binary.BigEndian.AppendUint32(k, uint32(r.Intn(8))^(1<<31))
			k = binary.BigEndian.AppendUint32(k, uint32(i))
			keys = append(keys, append(k, make([]byte, 20)...))
		}
		return keys
	},
	// The same order shared by 64 torrents.
	"pieces64": func() [][]byte {
		r := rand.New(rand.NewSource(1))
		var keys [][]byte
		for i := range 8192 {
			k := []byte{^byte(1), 1}
			k = binary.BigEndian.AppendUint32(k, uint32(r.Intn(3))^(1<<31))
			k = binary.BigEndian.AppendUint32(k, uint32(i/64))
			var ih [20]byte
			ih[0], ih[19] = byte(i%64), byte(i%64*7)
			keys = append(keys, append(k, ih[:]...))
		}
		return keys
	},
	// The tracker announce table: infohash, then announce URL.
	"tracker": func() [][]byte {
		r := rand.New(rand.NewSource(1))
		var keys [][]byte
		for range 8192 / 8 {
			var ih [20]byte
			r.Read(ih[:])
			for tr := range 8 {
				keys = append(keys, fmt.Appendf(ih[:], "udp://tracker%d.example.org:%d/announce", tr, 6969+tr))
			}
		}
		return keys
	},
	"uint64": func() [][]byte {
		r := rand.New(rand.NewSource(1))
		var keys [][]byte
		for range 8192 {
			keys = append(keys, binary.BigEndian.AppendUint64(nil, r.Uint64()))
		}
		return keys
	},
	"dense": func() [][]byte {
		var keys [][]byte
		for i := range 8192 {
			keys = append(keys, binary.BigEndian.AppendUint64(nil, uint64(i)))
		}
		return keys
	},
}

type nodeSearch interface {
	// search returns the position of key, which is present.
	search(key []byte) int
	bytes() int
}

// Front coded, searched linearly as block.search does.
type fcNode struct {
	shared, first []uint8
	end           []uint32
	data          []byte
}

func newFCNode(keys [][]byte) *fcNode {
	n := &fcNode{}
	var prev []byte
	for i, k := range keys {
		s := 0
		if i > 0 {
			s = min(lcp(prev, k), maxShared)
		}
		n.shared = append(n.shared, uint8(s))
		n.first = append(n.first, k[s])
		n.data = append(n.data, k[s:]...)
		n.end = append(n.end, uint32(len(n.data)))
		prev = k
	}
	return n
}

func (b *fcNode) bytes() int { return len(b.shared)*6 + len(b.data) }

func (b *fcNode) search(key []byte) int {
	k0 := b.data[:b.end[0]]
	l := lcp(key, k0)
	if l == len(k0) {
		if l == len(key) {
			return 0
		}
	} else if l == len(key) || key[l] < k0[l] {
		return 0
	}
	m := min(l, maxShared)
	i := 1
	for ; i < len(b.shared); i++ {
		s := int(b.shared[i])
		if s > m {
			continue
		}
		if s < m {
			return i
		}
		c, p := b.first[i], key[m]
		if p > c {
			continue
		}
		if p < c {
			return i
		}
		suf := b.data[b.end[i-1]+1 : b.end[i]]
		rest := key[m+1:]
		l := lcp(rest, suf)
		if l == len(suf) {
			if l == len(rest) {
				return i
			}
		} else if l == len(rest) || rest[l] < suf[l] {
			return i
		}
		m = min(m+1+l, maxShared)
	}
	return i
}

// The same without the array of first bytes: a key that shares as much as
// the probe has matched is compared in data.
type fcNoFirst struct{ *fcNode }

func (b fcNoFirst) bytes() int { return len(b.shared)*5 + len(b.data) }

func (b fcNoFirst) search(key []byte) int {
	k0 := b.data[:b.end[0]]
	l := lcp(key, k0)
	if l == len(k0) {
		if l == len(key) {
			return 0
		}
	} else if l == len(key) || key[l] < k0[l] {
		return 0
	}
	m := min(l, maxShared)
	i := 1
	for ; i < len(b.shared); i++ {
		s := int(b.shared[i])
		if s > m {
			continue
		}
		if s < m {
			return i
		}
		suf := b.data[b.end[i-1]:b.end[i]]
		rest := key[m:]
		l := lcp(rest, suf)
		if l == len(suf) {
			if l == len(rest) {
				return i
			}
		} else if l == len(rest) || rest[l] < suf[l] {
			return i
		}
		m = min(m+l, maxShared)
	}
	return i
}

// The same without using the shared lengths to skip keys: every key is
// rebuilt and compared, as a reader of a front-coded block that only knows
// the format would.
type fcNaive struct{ *fcNode }

func (b fcNaive) search(key []byte) int {
	var buf [256]byte
	cur := buf[:0]
	at := uint32(0)
	i := 0
	for ; i < len(b.shared); i++ {
		cur = append(cur[:b.shared[i]], b.data[at:b.end[i]]...)
		at = b.end[i]
		if bytes.Compare(cur, key) >= 0 {
			return i
		}
	}
	return i
}

// Front coded with restart points, as LevelDB's blocks are: every r-th key
// is stored whole, the restarts are binary searched, and the keys after one
// are scanned as fcNode scans.
type fcRestart struct {
	r      int
	groups []*fcNode
	heads  [][]byte
	size   int
}

func newFCRestart(keys [][]byte, r int) *fcRestart {
	n := &fcRestart{r: r}
	for g := range slices.Chunk(keys, r) {
		gn := newFCNode(g)
		n.groups = append(n.groups, gn)
		n.heads = append(n.heads, g[0])
		n.size += gn.bytes() + 4
	}
	return n
}

func (b *fcRestart) bytes() int { return b.size }

func (b *fcRestart) search(key []byte) int {
	lo, hi := 0, len(b.heads)
	for lo < hi {
		mid := (lo + hi) / 2
		if bytes.Compare(b.heads[mid], key) <= 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return 0
	}
	return (lo-1)*b.r + b.groups[lo-1].search(key)
}

// Keys stored after the prefix that the whole node shares, each whole from
// there on, and binary searched.
type prefixNode struct {
	plen int
	end  []uint32
	data []byte
}

func newPrefixNode(keys [][]byte) *prefixNode {
	n := &prefixNode{plen: lcp(keys[0], keys[len(keys)-1])}
	for _, k := range keys {
		n.data = append(n.data, k[n.plen:]...)
		n.end = append(n.end, uint32(len(n.data)))
	}
	return n
}

func (b *prefixNode) bytes() int { return b.plen + len(b.end)*4 + len(b.data) }

func (b *prefixNode) key(i int) []byte {
	if i == 0 {
		return b.data[:b.end[0]]
	}
	return b.data[b.end[i-1]:b.end[i]]
}

func (b *prefixNode) search(key []byte) int {
	key = key[b.plen:]
	lo, hi := 0, len(b.end)
	for lo < hi {
		mid := (lo + hi) / 2
		if bytes.Compare(b.key(mid), key) < 0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// The same binary search, skipping the bytes the probe is known to share
// with everything left: the shorter of what it shares with the keys at
// either end of the range.
type prefixLCP struct{ *prefixNode }

func (b prefixLCP) search(key []byte) int {
	key = key[b.plen:]
	lo, hi := 0, len(b.end)
	mlo, mhi := 0, 0
	for lo < hi {
		mid := (lo + hi) / 2
		k := b.key(mid)
		m := min(mlo, mhi)
		m += lcp(k[m:], key[m:])
		if m < len(k) && (m == len(key) || key[m] < k[m]) || m == len(k) && m == len(key) {
			hi, mhi = mid, m
		} else {
			lo, mlo = mid+1, m
		}
	}
	return lo
}

// Keys after the node's prefix, with the first eight bytes of each also
// kept as a big-endian word in a dense array, as bbtree keeps inline keys.
// The words are binary searched, and keys are read only where words tie.
type headNode struct {
	*prefixNode
	heads []uint64
}

func head(k []byte) uint64 {
	var w [8]byte
	copy(w[:], k)
	return binary.BigEndian.Uint64(w[:])
}

func newHeadNode(keys [][]byte) *headNode {
	n := &headNode{prefixNode: newPrefixNode(keys)}
	for i := range keys {
		n.heads = append(n.heads, head(n.key(i)))
	}
	return n
}

func (b *headNode) bytes() int { return b.prefixNode.bytes() + 8*len(b.heads) }

func (b *headNode) search(key []byte) int {
	key = key[b.plen:]
	w := head(key)
	// Branchless lower bound.
	base, n := 0, len(b.heads)
	for n > 1 {
		half := n / 2
		if b.heads[base+half-1] < w {
			base += half
		}
		n -= half
	}
	if b.heads[base] < w {
		base++
	}
	for ; base < len(b.heads) && b.heads[base] == w; base++ {
		if bytes.Compare(b.key(base), key) >= 0 {
			break
		}
	}
	return base
}

func BenchmarkNodeSearch(b *testing.B) {
	layouts := []struct {
		name string
		new  func(keys [][]byte) nodeSearch
	}{
		{"frontcoded", func(k [][]byte) nodeSearch { return newFCNode(k) }},
		{"frontcoded-nofirst", func(k [][]byte) nodeSearch { return fcNoFirst{newFCNode(k)} }},
		{"frontcoded-naive", func(k [][]byte) nodeSearch { return fcNaive{newFCNode(k)} }},
		{"frontcoded-restart8", func(k [][]byte) nodeSearch { return newFCRestart(k, 8) }},
		{"prefix-binary", func(k [][]byte) nodeSearch { return newPrefixNode(k) }},
		{"prefix-binary-lcp", func(k [][]byte) nodeSearch { return prefixLCP{newPrefixNode(k)} }},
		{"prefix-heads", func(k [][]byte) nodeSearch { return newHeadNode(k) }},
	}
	for _, set := range []string{"pieces", "pieces64", "tracker", "uint64", "dense"} {
		keys := benchKeys[set]()
		slices.SortFunc(keys, bytes.Compare)
		keys = slices.CompactFunc(keys, bytes.Equal)
		keys = keys[:min(len(keys), 2048)/128*128]
		for _, size := range []int{16, 32, 64, 128} {
			for _, layout := range layouts {
				var nodes []nodeSearch
				total := 0
				for chunk := range slices.Chunk(keys, size) {
					nodes = append(nodes, layout.new(chunk))
					total += nodes[len(nodes)-1].bytes()
				}
				// Check it before timing it.
				for i, k := range keys {
					if got := nodes[i/size].search(k); got != i%size {
						b.Fatalf("%s: key %d found at %d of its node", layout.name, i, got)
					}
				}
				r := rand.New(rand.NewSource(2))
				probes := make([]int32, 4096)
				for i := range probes {
					probes[i] = int32(r.Intn(len(keys)))
				}
				b.Run(fmt.Sprintf("keys=%s/n=%d/layout=%s", set, size, layout.name), func(b *testing.B) {
					sink := 0
					for i := range b.N {
						p := int(probes[i%len(probes)])
						sink += nodes[p/size].search(keys[p])
					}
					_ = sink
					b.ReportMetric(float64(total)/float64(len(keys)), "B/key")
				})
			}
		}
	}
}
