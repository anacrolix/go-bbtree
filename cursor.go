package bbtree

// cursor is a position in a tree: a path from the root, the leaf it ends at
// and an entry in it. It is how iteration works without parent or sibling
// pointers.
type cursor[K, V any, L, I word] struct {
	t   *tree[K, V, L, I]
	pa  path[K, V, I]
	lf  *leaf[K, V, L] // nil when the cursor is not at an entry
	pos int
}

func (c *cursor[K, V, L, I]) valid() bool { return c.lf != nil }

func (c *cursor[K, V, L, I]) entry() *entry[K, V] { return &c.lf.ents[c.pos] }

// descend goes from child i of the frame at depth d-1 down the left or
// right border of that subtree, and returns its leaf.
func (c *cursor[K, V, L, I]) descend(d int, right bool) *leaf[K, V, L] {
	t := c.t
	p := t.root
	if d > 0 {
		p = c.pa[d-1].n.kids[c.pa[d-1].i]
	}
	for ; d < t.height; d++ {
		in := t.inodeOf(p)
		i := 0
		if right {
			i = int(in.n)
		}
		c.pa[d] = frame[K, V, I]{in, i}
		p = in.kids[i]
	}
	return t.leafOf(p)
}

func (c *cursor[K, V, L, I]) first() {
	if c.t.root == nil {
		c.lf = nil
		return
	}
	c.lf, c.pos = c.descend(0, false), 0
}

func (c *cursor[K, V, L, I]) last() {
	if c.t.root == nil {
		c.lf = nil
		return
	}
	c.lf = c.descend(0, true)
	c.pos = int(c.lf.n) - 1
}

// seek moves to the first entry whose key is not less than k.
func (c *cursor[K, V, L, I]) seek(k *K) (exact bool) {
	t := c.t
	if t.root == nil {
		c.lf = nil
		return false
	}
	p := t.c.probe(k)
	if n, order := t.sharedWith(&p); n < t.spLen {
		// k sorts before or after every key.
		if order < 0 {
			c.first()
		} else {
			c.lf = nil
		}
		return false
	}
	n := t.root
	for d := 0; d < t.height; d++ {
		in := t.inodeOf(n)
		i := t.route(in, &p)
		c.pa[d] = frame[K, V, I]{in, i}
		n = in.kids[i]
	}
	c.lf = t.leafOf(n)
	c.pos, exact = t.find(c.lf, &p)
	if c.pos == int(c.lf.n) {
		c.nextLeaf()
	}
	return exact
}

// seekBefore moves to the last entry whose key is less than k, or, if
// orEqual, not greater than k.
func (c *cursor[K, V, L, I]) seekBefore(k *K, orEqual bool) {
	exact := c.seek(k)
	if exact && orEqual {
		return
	}
	if c.lf == nil {
		c.last()
		return
	}
	c.prev()
}

func (c *cursor[K, V, L, I]) next() {
	c.pos++
	if c.pos == int(c.lf.n) {
		c.nextLeaf()
	}
}

func (c *cursor[K, V, L, I]) prev() {
	c.pos--
	if c.pos < 0 {
		c.prevLeaf()
	}
}

func (c *cursor[K, V, L, I]) nextLeaf() {
	d := c.t.height - 1
	for d >= 0 && c.pa[d].i == int(c.pa[d].n.n) {
		d--
	}
	if d < 0 {
		c.lf = nil
		return
	}
	c.pa[d].i++
	c.lf, c.pos = c.descend(d+1, false), 0
}

func (c *cursor[K, V, L, I]) prevLeaf() {
	d := c.t.height - 1
	for d >= 0 && c.pa[d].i == 0 {
		d--
	}
	if d < 0 {
		c.lf = nil
		return
	}
	c.pa[d].i--
	c.lf = c.descend(d+1, true)
	c.pos = int(c.lf.n) - 1
}

// forward yields the entries from the cursor's position on, a leaf at a
// time.
func (c *cursor[K, V, L, I]) forward(yield func(K, V) bool) {
	for c.lf != nil {
		ents := c.lf.ents[:c.lf.n]
		for i := c.pos; i < len(ents); i++ {
			if !yield(ents[i].k, ents[i].v) {
				return
			}
		}
		c.nextLeaf()
	}
}

// backward yields the entries from the cursor's position back.
func (c *cursor[K, V, L, I]) backward(yield func(K, V) bool) {
	for c.lf != nil {
		ents := c.lf.ents[:c.lf.n]
		for i := c.pos; i >= 0; i-- {
			if !yield(ents[i].k, ents[i].v) {
				return
			}
		}
		c.prevLeaf()
	}
}
