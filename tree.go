package bbtree

import (
	"math/bits"
	"unsafe"
)

// frame is one step of a descent: an internal node and the child taken.
type frame[K, V any, I word] struct {
	n *inode[K, V, I]
	i int
}

// path is a descent from the root: a frame per internal level. Nodes have no
// parent pointers; everything that needs to go back up keeps a path.
type path[K, V any, I word] [maxDepth]frame[K, V, I]

// tree is a B+-tree whose leaves have inline keys of type L and whose
// internal nodes have inline keys of type I.
type tree[K, V any, L, I word] struct {
	c      codec[K]
	root   unsafe.Pointer // *leaf if height is 0, else *inode; nil if empty
	height int            // internal levels above the leaves
	length int
	// 64 minus the bits of L and of I: what a window is shifted by to leave
	// an inline key.
	leafShift, nodeShift uint

	// The shared prefix: the first spLen bytes of sp, eight to a word, are
	// the leading bytes of every key's encoding. The root has no parent to
	// give it fences, and nodes along the tree's left and right borders
	// lack one, so the shared prefix stands in for a missing fence.
	sp    [maxPrefix / 8]uint64
	spLen int
	// For classWord keys, whose encoding is one word: a key shares the
	// prefix exactly when its word and sp[0] agree above this shift.
	spShift uint

	// last is the rightmost leaf while inserts keep appending to it, so
	// that ascending inserts skip the descent; nil otherwise. It is always
	// a leaf this tree owns.
	last *leaf[K, V, L]

	// own marks the nodes this tree may change in place. See owner.
	own *owner

	// noInline is set when the codec gives no inline keys: every inline key
	// is zero, and searches only compare keys.
	noInline bool
}

func newTree[K, V any, L, I word](c codec[K]) *tree[K, V, L, I] {
	var l L
	var i I
	return &tree[K, V, L, I]{
		own:       new(owner),
		c:         c,
		noInline:  c.class == classFunc && c.win == nil,
		leafShift: 64 - uint(unsafe.Sizeof(l))*8,
		nodeShift: 64 - uint(unsafe.Sizeof(i))*8,
	}
}

func (t *tree[K, V, L, I]) leafOf(p unsafe.Pointer) *leaf[K, V, L]   { return (*leaf[K, V, L])(p) }
func (t *tree[K, V, L, I]) inodeOf(p unsafe.Pointer) *inode[K, V, I] { return (*inode[K, V, I])(p) }

// leafInline returns the inline key of a probe in a leaf with the given
// prefix.
func (t *tree[K, V, L, I]) leafInline(p *probe[K], plen uint8) L {
	if t.c.class == classWord {
		return L(p.e << (uint(plen) * 8) >> t.leafShift)
	}
	return L(t.c.window(p, int(plen)) >> t.leafShift)
}

// nodeInline is leafInline for an internal node.
func (t *tree[K, V, L, I]) nodeInline(p *probe[K], plen uint8) I {
	if t.c.class == classWord {
		return I(p.e << (uint(plen) * 8) >> t.nodeShift)
	}
	return I(t.c.window(p, int(plen)) >> t.nodeShift)
}

func (t *tree[K, V, L, I]) leafInlineOfKey(k *K, plen uint8) L {
	p := t.c.probe(k)
	return t.leafInline(&p, plen)
}

func (t *tree[K, V, L, I]) nodeInlineOfKey(k *K, plen uint8) I {
	p := t.c.probe(k)
	return t.nodeInline(&p, plen)
}

// shares reports whether the probe's encoding starts with the shared
// prefix. A key that does not is not in the tree.
func (t *tree[K, V, L, I]) shares(p *probe[K]) bool {
	if t.c.class == classWord {
		return (p.e^t.sp[0])>>t.spShift == 0
	}
	n, _ := t.sharedWith(p)
	return n == t.spLen
}

func (t *tree[K, V, L, I]) setShared(n int) {
	t.spLen = n
	t.spShift = 64 - 8*uint(min(n, 8))
}

// sharedWith returns how many bytes of the shared prefix the probe's
// encoding starts with. If that is not all of them, order says whether the
// probe sorts before (-1) or after (+1) every key in the tree.
func (t *tree[K, V, L, I]) sharedWith(p *probe[K]) (n int, order int) {
	for off := 0; off < t.spLen; off += 8 {
		w, s := t.c.window(p, off), t.sp[off/8]
		if x := w ^ s; x != 0 {
			n = off + bits.LeadingZeros64(x)/8
			if n >= t.spLen {
				break
			}
			if w < s {
				return n, -1
			}
			return n, 1
		}
	}
	return t.spLen, 0
}

// find searches a leaf for the probe: its position, or where it would go.
// The probe must share the leaf's prefix, as every key routed to it does.
func (t *tree[K, V, L, I]) find(lf *leaf[K, V, L], p *probe[K]) (pos int, found bool) {
	n := int(lf.n)
	lo, hi := 0, n
	if !t.noInline {
		w := t.leafInline(p, lf.plen)
		lo = search(&lf.inl, w)
		if lo == n || lf.inl[lo] != w {
			return lo, false
		}
		// Inline keys tie: only now read keys.
		hi = runEnd(lf.inl[:], lo, n, w)
	}
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		c := t.c.compare(p, &lf.ents[m].k)
		if c == 0 {
			return m, true
		}
		if c > 0 {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo, false
}

// route returns the child of an internal node that the probe belongs under:
// the number of separators no greater than it.
func (t *tree[K, V, L, I]) route(in *inode[K, V, I], p *probe[K]) int {
	n := int(in.n)
	lo, hi := 0, n
	if !t.noInline {
		w := t.nodeInline(p, in.plen)
		lo = search(&in.inl, w)
		if lo == n || in.inl[lo] != w {
			return lo
		}
		hi = runEnd(in.inl[:], lo, n, w)
	}
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if t.c.compare(p, &in.seps[m]) >= 0 {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

func (t *tree[K, V, L, I]) get(k *K) (v V, ok bool) {
	if t.root == nil {
		return v, false
	}
	p := t.c.probe(k)
	if !t.shares(&p) {
		return v, false
	}
	lf := t.descend(&p)
	pos, found := t.find(lf, &p)
	if !found {
		return v, false
	}
	return lf.ents[pos].v, true
}

// descend returns the leaf the probe belongs in.
func (t *tree[K, V, L, I]) descend(p *probe[K]) *leaf[K, V, L] {
	n := t.root
	for d := t.height; d > 0; d-- {
		in := t.inodeOf(n)
		n = in.kids[t.route(in, p)]
	}
	return t.leafOf(n)
}

// descendPath is descend, recording the path. Most operations change one
// leaf and need no path; those that find they must change the tree's shape
// descend again with this.
func (t *tree[K, V, L, I]) descendPath(p *probe[K], pa *path[K, V, I]) *leaf[K, V, L] {
	n := t.root
	for d := 0; d < t.height; d++ {
		in := t.inodeOf(n)
		i := t.route(in, p)
		pa[d] = frame[K, V, I]{in, i}
		n = in.kids[i]
	}
	return t.leafOf(n)
}

// newLeaf and newNode make empty nodes that this tree owns.
func (t *tree[K, V, L, I]) newLeaf() *leaf[K, V, L] {
	return &leaf[K, V, L]{owner: t.own}
}

func (t *tree[K, V, L, I]) newNode() *inode[K, V, I] {
	return &inode[K, V, I]{owner: t.own}
}

// ownLeaf returns the leaf that is child i of an internal node this tree
// owns, in a form the tree may change: the leaf itself if the tree owns it,
// else a copy put in its place. The leaf it copied is left as it was, for
// the trees that still share it.
func (t *tree[K, V, L, I]) ownLeaf(par *inode[K, V, I], i int) *leaf[K, V, L] {
	lf := t.leafOf(par.kids[i])
	if lf.owner != t.own {
		c := *lf
		c.owner = t.own
		lf = &c
		par.kids[i] = unsafe.Pointer(lf)
	}
	return lf
}

// ownNode is ownLeaf for a child that is an internal node. The copy shares
// the original's children.
func (t *tree[K, V, L, I]) ownNode(par *inode[K, V, I], i int) *inode[K, V, I] {
	in := t.inodeOf(par.kids[i])
	if in.owner != t.own {
		c := *in
		c.owner = t.own
		in = &c
		par.kids[i] = unsafe.Pointer(in)
	}
	return in
}

// ownRoot is ownNode for the root, when it is an internal node.
func (t *tree[K, V, L, I]) ownRoot() *inode[K, V, I] {
	in := t.inodeOf(t.root)
	if in.owner != t.own {
		c := *in
		c.owner = t.own
		in = &c
		t.root = unsafe.Pointer(in)
	}
	return in
}

// ownRootLeaf is ownLeaf for the root, when it is a leaf.
func (t *tree[K, V, L, I]) ownRootLeaf() *leaf[K, V, L] {
	lf := t.leafOf(t.root)
	if lf.owner != t.own {
		c := *lf
		c.owner = t.own
		lf = &c
		t.root = unsafe.Pointer(lf)
	}
	return lf
}

// descendOwned is descend for a change to the leaf: every node on the way,
// and the leaf, is one the tree owns when it returns. After a clone that
// copies one path's nodes, the first time each is reached; a tree that
// shares nothing pays a comparison a level.
func (t *tree[K, V, L, I]) descendOwned(p *probe[K]) *leaf[K, V, L] {
	if t.height == 0 {
		return t.ownRootLeaf()
	}
	in := t.ownRoot()
	for d := t.height; d > 1; d-- {
		in = t.ownNode(in, t.route(in, p))
	}
	return t.ownLeaf(in, t.route(in, p))
}

// clone returns a tree with this tree's entries, sharing all of its nodes.
// Neither owns any node afterwards.
func (t *tree[K, V, L, I]) clone() *tree[K, V, L, I] {
	t.own, t.last = new(owner), nil
	c := *t
	c.own = new(owner)
	return &c
}

// fences returns the separators on either side of the node that the first
// depth frames of the path lead to: the greatest separator below its keys
// and the least above them. Either is nil where no ancestor has one.
func (t *tree[K, V, L, I]) fences(pa *path[K, V, I], depth int) (lo, hi *K) {
	for d := depth - 1; d >= 0 && (lo == nil || hi == nil); d-- {
		in, i := pa[d].n, pa[d].i
		if lo == nil && i > 0 {
			lo = &in.seps[i-1]
		}
		if hi == nil && i < int(in.n) {
			hi = &in.seps[i]
		}
	}
	return lo, hi
}

// prefixFor returns the prefix of a node with the given fences: what the
// fences share, or the tree's shared prefix where one is missing.
func (t *tree[K, V, L, I]) prefixFor(lo, hi *K) uint8 {
	if lo == nil || hi == nil {
		return uint8(t.spLen)
	}
	return uint8(t.c.commonPrefix(lo, hi))
}

// fitLeaf gives a leaf a prefix and derives its inline keys from its keys.
func (t *tree[K, V, L, I]) fitLeaf(lf *leaf[K, V, L], plen uint8) {
	lf.plen = plen
	n := int(lf.n)
	for i := 0; i < n; i++ {
		lf.inl[i] = t.leafInlineOfKey(&lf.ents[i].k, plen)
	}
	for i := n; i < leafCap; i++ {
		lf.inl[i] = ^L(0)
	}
}

// fitNode is fitLeaf for an internal node.
func (t *tree[K, V, L, I]) fitNode(in *inode[K, V, I], plen uint8) {
	in.plen = plen
	n := int(in.n)
	for i := 0; i < n; i++ {
		in.inl[i] = t.nodeInlineOfKey(&in.seps[i], plen)
	}
	for i := n; i < nodeCap; i++ {
		in.inl[i] = ^I(0)
	}
}

// refitLeaf fits the leaf that the path leads to, at child index i of its
// parent, to its current fences.
func (t *tree[K, V, L, I]) refitLeaf(pa *path[K, V, I], lf *leaf[K, V, L], i int) {
	d := t.height - 1
	saved := pa[d].i
	pa[d].i = i
	t.fitLeaf(lf, t.prefixFor(t.fences(pa, t.height)))
	pa[d].i = saved
}

// refitNode is refitLeaf for the internal node at the given depth.
func (t *tree[K, V, L, I]) refitNode(pa *path[K, V, I], in *inode[K, V, I], depth, i int) {
	saved := pa[depth-1].i
	pa[depth-1].i = i
	t.fitNode(in, t.prefixFor(t.fences(pa, depth)))
	pa[depth-1].i = saved
}

// startShared makes the first key's encoding the shared prefix.
func (t *tree[K, V, L, I]) startShared(k *K) {
	if t.noInline {
		// Every encoding is empty: there is nothing to share.
		return
	}
	p := t.c.probe(k)
	for i := range t.sp {
		t.sp[i] = t.c.window(&p, i*8)
	}
	t.setShared(maxPrefix)
}

// shrinkShared cuts the shared prefix to n bytes, for a key that shares no
// more, and refits the nodes that took it for a missing fence: the root and
// those along the borders.
func (t *tree[K, V, L, I]) shrinkShared(n int) {
	t.setShared(n)
	if t.height == 0 {
		if lf := t.ownRootLeaf(); int(lf.plen) > n {
			t.fitLeaf(lf, uint8(n))
		}
		return
	}
	for _, right := range [2]bool{false, true} {
		in := t.ownRoot()
		for d := t.height; ; d-- {
			if int(in.plen) > n {
				t.fitNode(in, uint8(n))
			}
			i := 0
			if right {
				i = int(in.n)
			}
			if d == 1 {
				if lf := t.ownLeaf(in, i); int(lf.plen) > n {
					t.fitLeaf(lf, uint8(n))
				}
				break
			}
			in = t.ownNode(in, i)
		}
	}
}

func (t *tree[K, V, L, I]) set(k *K, v V) (old V, replaced bool) {
	if t.root == nil {
		t.startShared(k)
		lf := t.newLeaf()
		lf.n = 1
		lf.ents[0] = entry[K, V]{*k, v}
		t.fitLeaf(lf, uint8(t.spLen))
		t.root, t.height, t.length = unsafe.Pointer(lf), 0, 1
		return old, false
	}
	p := t.c.probe(k)
	if last := t.last; last != nil {
		// The last insert appended to the rightmost leaf. If this one does
		// too, and there is room, it needs no descent.
		if n := int(last.n); n == leafCap {
			// Full: descend, and split below if this is an append.
		} else if t.c.compare(&p, &last.ents[n-1].k) > 0 && t.shares(&p) {
			last.inl[n] = t.leafInline(&p, last.plen)
			last.ents[n] = entry[K, V]{*k, v}
			last.n++
			t.length++
			return old, false
		} else {
			t.last = nil
		}
	}
	if !t.shares(&p) {
		n, _ := t.sharedWith(&p)
		t.shrinkShared(n)
	}
	lf := t.descendOwned(&p)
	pos, found := t.find(lf, &p)
	if found {
		old = lf.ents[pos].v
		lf.ents[pos].v = v
		return old, true
	}
	t.length++
	if lf.n < leafCap {
		n := int(lf.n)
		copy(lf.inl[pos+1:n+1], lf.inl[pos:n])
		copy(lf.ents[pos+1:n+1], lf.ents[pos:n])
		lf.inl[pos] = t.leafInline(&p, lf.plen)
		lf.ents[pos] = entry[K, V]{*k, v}
		lf.n++
		return old, false
	}
	var pa path[K, V, I]
	t.descendPath(&p, &pa)
	t.splitLeaf(&pa, lf, pos, k, v)
	return old, false
}

// splitLeaf splits a full leaf around a new entry that belongs at pos.
func (t *tree[K, V, L, I]) splitLeaf(pa *path[K, V, I], lf *leaf[K, V, L], pos int, k *K, v V) {
	lo, hi := t.fences(pa, t.height)
	// How many of the leafCap+1 entries stay left. An append at the tree's
	// right border leaves the left leaf nearly full: ascending inserts then
	// fill their leaves instead of halving them.
	nl := (leafCap + 1) / 2
	right := t.newLeaf()
	t.last = nil
	if pos == leafCap && hi == nil {
		nl = leafCap + 1 - minLeaf
		t.last = right
	}
	// Inline keys move with their entries. They stay as they are unless
	// the half they land in gets a longer prefix.
	e, w := entry[K, V]{*k, v}, t.leafInlineOfKey(k, lf.plen)
	if pos < nl {
		copy(right.ents[:], lf.ents[nl-1:])
		copy(right.inl[:], lf.inl[nl-1:])
		clear(lf.ents[nl-1:])
		copy(lf.ents[pos+1:nl], lf.ents[pos:nl-1])
		copy(lf.inl[pos+1:nl], lf.inl[pos:nl-1])
		lf.ents[pos], lf.inl[pos] = e, w
	} else {
		copy(right.ents[:], lf.ents[nl:pos])
		copy(right.inl[:], lf.inl[nl:pos])
		right.ents[pos-nl], right.inl[pos-nl] = e, w
		copy(right.ents[pos-nl+1:], lf.ents[pos:])
		copy(right.inl[pos-nl+1:], lf.inl[pos:])
		clear(lf.ents[nl:])
	}
	nr := leafCap + 1 - nl
	lf.n, right.n = uint16(nl), uint16(nr)
	for i := nl; i < leafCap; i++ {
		lf.inl[i] = ^L(0)
	}
	for i := nr; i < leafCap; i++ {
		right.inl[i] = ^L(0)
	}
	right.plen = lf.plen
	// The right leaf's first key is the separator: the fence between the
	// halves, so each half's prefix can only have grown.
	sep := right.ents[0].k
	if plen := t.prefixFor(lo, &sep); plen != lf.plen {
		t.fitLeaf(lf, plen)
	}
	if plen := t.prefixFor(&sep, hi); plen != right.plen {
		t.fitLeaf(right, plen)
	}
	t.insertUp(pa, t.height-1, sep, unsafe.Pointer(right))
}

// insertUp adds a separator and the child right of it to the internal node
// at depth d of the path, splitting upward while nodes are full.
func (t *tree[K, V, L, I]) insertUp(pa *path[K, V, I], d int, key K, child unsafe.Pointer) {
	for ; d >= 0; d-- {
		in, i := pa[d].n, pa[d].i
		n := int(in.n)
		if n < nodeCap {
			copy(in.inl[i+1:n+1], in.inl[i:n])
			copy(in.seps[i+1:n+1], in.seps[i:n])
			copy(in.kids[i+2:n+2], in.kids[i+1:n+1])
			in.inl[i] = t.nodeInlineOfKey(&key, in.plen)
			in.seps[i] = key
			in.kids[i+1] = child
			in.n++
			return
		}
		lo, hi := t.fences(pa, d)
		// The nodeCap+1 separators and nodeCap+2 children, in order.
		var seps [nodeCap + 1]K
		var kids [nodeCap + 2]unsafe.Pointer
		copy(seps[:i], in.seps[:i])
		seps[i] = key
		copy(seps[i+1:], in.seps[i:])
		copy(kids[:i+1], in.kids[:i+1])
		kids[i+1] = child
		copy(kids[i+2:], in.kids[i+1:])
		// Separator m moves up; as in a leaf, an append at the right border
		// leaves the left node nearly full.
		m := (nodeCap + 1) / 2
		if i == nodeCap && hi == nil {
			m = nodeCap - minNode
		}
		right := t.newNode()
		clear(in.seps[:])
		clear(in.kids[:])
		copy(in.seps[:], seps[:m])
		copy(in.kids[:], kids[:m+1])
		copy(right.seps[:], seps[m+1:])
		copy(right.kids[:], kids[m+1:])
		in.n, right.n = uint16(m), uint16(nodeCap-m)
		key = seps[m]
		t.fitNode(in, t.prefixFor(lo, &key))
		t.fitNode(right, t.prefixFor(&key, hi))
		child = unsafe.Pointer(right)
	}
	root := t.newNode()
	root.n = 1
	root.seps[0] = key
	root.kids[0], root.kids[1] = t.root, child
	t.fitNode(root, uint8(t.spLen))
	t.root = unsafe.Pointer(root)
	t.height++
}

func (t *tree[K, V, L, I]) delete(k *K) (old V, removed bool) {
	if t.root == nil {
		return old, false
	}
	p := t.c.probe(k)
	if !t.shares(&p) {
		return old, false
	}
	lf := t.descend(&p)
	pos, found := t.find(lf, &p)
	if !found {
		return old, false
	}
	if lf.owner != t.own {
		// Only now that there is something to remove: a miss copies
		// nothing. The copy has the key where the original does.
		lf = t.descendOwned(&p)
	}
	old = lf.ents[pos].v
	last := int(lf.n) - 1
	copy(lf.inl[pos:last], lf.inl[pos+1:last+1])
	copy(lf.ents[pos:last], lf.ents[pos+1:last+1])
	lf.inl[last] = ^L(0)
	lf.ents[last] = entry[K, V]{}
	lf.n--
	t.length--
	t.last = nil
	if t.height == 0 {
		if lf.n == 0 {
			t.root = nil
		}
		return old, true
	}
	if lf.n < minLeaf {
		// The key is gone, but it still routes to its leaf.
		var pa path[K, V, I]
		t.descendPath(&p, &pa)
		t.rebalanceLeaf(&pa, lf)
	}
	return old, true
}

// setSep replaces separator i of an internal node.
func (t *tree[K, V, L, I]) setSep(in *inode[K, V, I], i int, k K) {
	in.seps[i] = k
	in.inl[i] = t.nodeInlineOfKey(&in.seps[i], in.plen)
}

// dropSep removes separator i of an internal node and the child right of
// it.
func (t *tree[K, V, L, I]) dropSep(in *inode[K, V, I], i int) {
	last := int(in.n) - 1
	copy(in.inl[i:last], in.inl[i+1:last+1])
	copy(in.seps[i:last], in.seps[i+1:last+1])
	copy(in.kids[i+1:last+1], in.kids[i+2:last+2])
	in.inl[last] = ^I(0)
	var zero K
	in.seps[last] = zero
	in.kids[last+1] = nil
	in.n--
}

// rebalanceLeaf merges an underfull leaf with a sibling if the two fit in
// one with room to spare, and otherwise evens them out. A move changes the
// separator between them, and with it a fence of each, so both are
// refitted; a merge widens the fences of what is left.
func (t *tree[K, V, L, I]) rebalanceLeaf(pa *path[K, V, I], lf *leaf[K, V, L]) {
	d := t.height - 1
	par, i := pa[d].n, pa[d].i
	n := int(lf.n)
	if i > 0 {
		// Either way the left sibling is written to.
		left := t.ownLeaf(par, i-1)
		ln := int(left.n)
		if ln+n > mergeMax {
			k := max((ln-n)/2, 1)
			copy(lf.ents[k:n+k], lf.ents[:n])
			copy(lf.ents[:k], left.ents[ln-k:ln])
			clear(left.ents[ln-k : ln])
			left.n, lf.n = uint16(ln-k), uint16(n+k)
			t.setSep(par, i-1, lf.ents[0].k)
			t.refitLeaf(pa, left, i-1)
			t.refitLeaf(pa, lf, i)
			return
		}
		copy(left.ents[ln:], lf.ents[:n])
		left.n = uint16(ln + n)
		t.dropSep(par, i-1)
		pa[d].i = i - 1
		t.refitLeaf(pa, left, i-1)
	} else {
		right := t.leafOf(par.kids[1])
		rn := int(right.n)
		if rn+n > mergeMax {
			// A merge only reads the right sibling; this writes to it.
			right = t.ownLeaf(par, 1)
			k := max((rn-n)/2, 1)
			copy(lf.ents[n:], right.ents[:k])
			copy(right.ents[:rn-k], right.ents[k:rn])
			clear(right.ents[rn-k : rn])
			lf.n, right.n = uint16(n+k), uint16(rn-k)
			t.setSep(par, 0, right.ents[0].k)
			t.refitLeaf(pa, lf, 0)
			t.refitLeaf(pa, right, 1)
			return
		}
		copy(lf.ents[n:], right.ents[:rn])
		lf.n = uint16(n + rn)
		t.dropSep(par, 0)
		t.refitLeaf(pa, lf, 0)
	}
	t.rebalanceNode(pa, d)
}

// rebalanceNode does for the internal node at depth d, and its ancestors,
// what rebalanceLeaf does for a leaf. Between internal nodes a separator
// moves through the parent, so the fences of the nodes below do not change.
func (t *tree[K, V, L, I]) rebalanceNode(pa *path[K, V, I], d int) {
	for ; ; d-- {
		in := pa[d].n
		n := int(in.n)
		if d == 0 {
			if n == 0 {
				t.root = in.kids[0]
				t.height--
			}
			return
		}
		if n >= minNode {
			return
		}
		par, i := pa[d-1].n, pa[d-1].i
		if i > 0 {
			left := t.ownNode(par, i-1)
			ln := int(left.n)
			if ln+n+1 > mergeMax {
				k := max((ln-n)/2, 1)
				copy(in.seps[k:n+k], in.seps[:n])
				copy(in.kids[k:n+k+1], in.kids[:n+1])
				in.seps[k-1] = par.seps[i-1]
				copy(in.seps[:k-1], left.seps[ln-k+1:ln])
				copy(in.kids[:k], left.kids[ln-k+1:ln+1])
				t.setSep(par, i-1, left.seps[ln-k])
				clear(left.seps[ln-k : ln])
				clear(left.kids[ln-k+1 : ln+1])
				left.n, in.n = uint16(ln-k), uint16(n+k)
				t.refitNode(pa, left, d, i-1)
				t.refitNode(pa, in, d, i)
				return
			}
			left.seps[ln] = par.seps[i-1]
			copy(left.seps[ln+1:], in.seps[:n])
			copy(left.kids[ln+1:], in.kids[:n+1])
			left.n = uint16(ln + 1 + n)
			t.dropSep(par, i-1)
			pa[d-1].i = i - 1
			t.refitNode(pa, left, d, i-1)
		} else {
			right := t.inodeOf(par.kids[1])
			rn := int(right.n)
			if rn+n+1 > mergeMax {
				right = t.ownNode(par, 1)
				k := max((rn-n)/2, 1)
				in.seps[n] = par.seps[0]
				copy(in.seps[n+1:], right.seps[:k-1])
				copy(in.kids[n+1:], right.kids[:k])
				t.setSep(par, 0, right.seps[k-1])
				copy(right.seps[:rn-k], right.seps[k:rn])
				copy(right.kids[:rn-k+1], right.kids[k:rn+1])
				clear(right.seps[rn-k : rn])
				clear(right.kids[rn-k+1 : rn+1])
				in.n, right.n = uint16(n+k), uint16(rn-k)
				t.refitNode(pa, in, d, 0)
				t.refitNode(pa, right, d, 1)
				return
			}
			in.seps[n] = par.seps[0]
			copy(in.seps[n+1:], right.seps[:rn])
			copy(in.kids[n+1:], right.kids[:rn+1])
			in.n = uint16(n + 1 + rn)
			t.dropSep(par, 0)
			t.refitNode(pa, in, d, 0)
		}
	}
}

func (t *tree[K, V, L, I]) clear() {
	t.root, t.height, t.length, t.last = nil, 0, 0, nil
}
