# fcbtree

An ordered map with byte-string keys, stored front coded: each key in a node
omits the prefix it shares with the key before it.

```go
// Byte keys.
var t fcbtree.Tree[int]
t.Set([]byte("pear"), 3)
v, ok := t.Get([]byte("pear"))
for k, v := range t.Ascend([]byte("b")) { ... }

// Any key type, marshalled once so that the bytes sort as the keys should.
m := fcbtree.NewMap[pieceKey, state](func(b []byte, k pieceKey) []byte {
	b = append(b, ^k.priority)                              // descending
	b = binary.BigEndian.AppendUint32(b, k.availability^(1<<31)) // signed
	return binary.BigEndian.AppendUint32(b, k.index)
})
m.Set(k, s)
for k, s := range m.All() { ... } // hands back the stored k: nothing is unmarshalled
```

It is for composite keys: instead of ordering entries with a comparison
function that looks at one field after another, marshal the fields into bytes
that sort the same way and let the tree compare bytes. `Tree` is not safe for
concurrent use. **Status: new and experimental.**

## Design

- **B+-tree, 32 keys a node.** Values are only in leaves, in an array beside
  the leaf's keys, and leaves are linked.
- **Front-coded keys.** A node holds, for each key, the length of the prefix
  it shares with the key before it (one byte, so at most 255), the first byte
  after that, the end of its remaining bytes, and those bytes in one buffer.
  The first key of a node is whole, so a node can be read on its own.
- **Linear search that skips.** A search keeps `m`, how many bytes the probe
  shares with the key it last passed. The next key shares `s` bytes with that
  same key. If `s > m` the key is smaller than the probe, without reading it.
  If `s < m` it is greater, and the search is over. Only if `s == m` are bytes
  compared, starting with the one first byte kept in the node; the key buffer
  is read only when that byte ties.
- **Short separators.** An inner node's separators are not keys: each is the
  shortest byte string that divides two leaves, their first differing byte
  and what comes before it. Separators are front coded like keys.
- **Changes are local.** Inserting or deleting a key re-encodes at most the
  key after it, and the search has already measured what that takes.
- **Appends skip the descent**, and a leaf split by an append stays full, so
  ascending inserts leave leaves 97% full.

## Findings

Measured on a shared 4-core Xeon VM at 2.1–2.3 GHz, which is noisy: treat
differences under 10% as nothing.

### Linear or binary search within a node

`BenchmarkNodeSearch` searches nodes built from five key sets in seven
layouts. Nanoseconds per search of a 32-key node, and bytes stored per key:

| layout | pieces | pieces, 64 torrents | tracker | uint64 | dense ints |
|---|--:|--:|--:|--:|--:|
| front coded, linear with skipping (this package) | 74 (27 B) | 59 (26 B) | 63 (37 B) | 59 (13 B) | 50 (7 B) |
| the same without the first-byte array | 90 | 97 | 80 | 89 | 94 |
| front coded, every key rebuilt and compared | 223 | 220 | 150 | 175 | 185 |
| front coded, restart point every 8 keys, binary then linear | 77 | 72 | 71 | 66 | 60 |
| node prefix stripped, whole suffixes, binary search | 70 (27 B) | 69 (25 B) | 77 (64 B) | 62 (12 B) | 75 (5 B) |
| the same, skipping bytes known to match | 77 | 73 | 90 | 68 | 55 |
| node prefix stripped, 8-byte words inline, branchless binary | 51 (35 B) | 50 (33 B) | 80 (72 B) | 50 (20 B) | 55 (13 B) |

- **For front-coded keys, linear search is the one to use.** Front coding
  has to be decoded in order anyway, and the skipping scan settles most keys
  with one comparison of two small integers. It is level with or ahead of
  binary search over whole suffixes at 16, 32 and 64 keys a node, and 5–15%
  behind only at 128. Restart points, which make a front-coded node binary
  searchable, pay only at 128 keys too.
- **The skipping is what makes linear search viable.** A scan that rebuilds
  and compares every key is two to four times slower.
- **The fastest search is binary over fixed-width words kept inline**, as
  the parent package does, when the bytes that tell keys apart fall in the
  word: 15–30% faster on three of the five key sets. It costs 8 bytes a key,
  and it loses on long keys that tie in their first 8 bytes (tracker: a
  20-byte infohash, then a URL).
- Whole trees prefer small nodes for other reasons too: 16 and 32 keys a
  node are level, and 64 is up to 25% slower for lookups and updates, which
  move more bytes, and faster only for scans.

### Using long common prefixes

What paid, in order:

1. **Skip on shared lengths** (above). The longer the shared prefixes, the
   fewer bytes are ever compared: a lookup compares the probe's bytes about
   once per level, however many keys it passes.
2. **Keep the first unshared byte in the node.** Searches take 20–90% longer
   without it, for one byte a key: most comparisons that have to look at
   bytes are settled by that byte without touching the key buffer.
3. **Store prefixes once.** Tracker keys go from 60 to 32 bytes, dense
   integers from 8 to 1.3. This is space, and so cache, rather than
   comparisons.
4. **Cut separators short.** Piece-order separators are 2.4 bytes instead
   of 30, so the inner nodes are a few cache lines.

What did not pay:

- **Carrying the matched length down the tree**, so that a node's first key
  is compared from where the probe is known to match its bounds. Correct, and
  no faster: the first key is one cache miss either way.
- **Testing eight shared lengths at once** with word arithmetic. Slower:
  on real keys too many keys share exactly as much as the probe has matched.

And one limit: **only prefixes compress.** The piece order's key ends in a
20-byte infohash that is the same for every piece of a torrent but comes
after the piece index, so 21 of its 30 bytes are stored for every key. A key
whose constant fields come first, or that carries a short id instead of a
hash, compresses to a few bytes.

### Where to keep values

`BenchmarkValueLayout`, 8,192 piece-order keys, values of 8, 32 and 128
bytes. Nanoseconds per operation; the scan is per entry.

| | in leaves (this package) | in every node (classic B-tree) | in a slab, handles in leaves |
|---|--:|--:|--:|
| get, 8 / 32 / 128 B | 119 / 116 / 144 | 116 / 122 / 154 | 115 / 120 / 135 |
| insert | 222 / 263 / 372 | 237 / 281 / 396 | 264 / 313 / 473 |
| delete + insert | 300 / 307 / 378 | 367 / 392 / 585 | 298 / 294 / 364 |
| scan values | 1.9 / 2.8 / 6.8 | 1.9 / 2.5 / 7.3 | 2.2 / 3.4 / 9.3 |

- **B+-tree leaves are the best all round.** Keeping values in every node
  looks up no faster, inserts 7% slower and deletes 20–55% slower, because a
  delete from an inner node has to bring a key up from a leaf.
- **A separate slab** saves moving values within a leaf, which shows only
  for large values under churn (4% at 128 bytes), and costs 19–27% on
  inserts and 15–35% on scans, which no longer read memory in order.
- Keeping a leaf's values unsorted behind a small sorted index was within
  noise of keeping them sorted, and was dropped.

Either way the values are never mixed with key bytes, so a scan of values
reads no keys, and `Map` uses that to keep the original key beside the value
rather than unmarshal one.

### On anacrolix/torrent's workloads

Against the trees and keys tried before on the same benchmarks:

**Tracker announce tables** (`BenchmarkInfohashAnnounce*`, records of 100+
bytes, keys of 30–90 bytes):

| | time | allocations |
|---|--:|--:|
| comparison functions on anacrolix/btree (master) | 170 µs | 171 |
| marshalled string keys on anacrolix/btree | 134 µs, −21% | 270, +58% |
| fcbtree | 94 µs, −45% | 174, +2% |

**Piece request order** (`BenchmarkPieceOrderKeys`, 30-byte keys):

| | churn | churn, 64 torrents | scan | 
|---|--:|--:|--:|
| multiless comparison on anacrolix/btree (master) | 4.19 ms | 34.6 ms | 66 µs |
| 32-byte array keys, anacrolix/btree | +37% | +7% | +150% |
| string keys, anacrolix/btree | ~ | −23% | +50% |
| string keys, go-bbtree | ~ | −21% | +58% |
| fcbtree | −24% | −40% | ~ |
| key packed into two integers, anacrolix/btree | −32% | −48% | ~ |
| the same behind pointers | −51% | −62% | +17% |

fcbtree is the first byte-keyed tree that beats the comparison function
there without slowing the scan, which is the hot path. It answers what made
byte keys slow before: keys are compared in place instead of being passed by
value to a callback, a node moves compressed bytes instead of 40-byte items,
and a scan reads stored items instead of decoding keys. A key that fits in
two integers is still faster to update. `BenchmarkRequestStrategy` and
`BenchmarkUpdatePiecePriorities` do not change, as with every tree tried: the
tree is not what they wait for.

### Against other maps

`bench/bytes_test.go`, nanoseconds per operation with 100,000 keys:

| | fcbtree | go-bbtree, string keys | tidwall/btree | anacrolix/btree |
|---|--:|--:|--:|--:|
| pieces: get | 300 | 354 | 331 | 498 |
| pieces: insert, random | 385 | 324 | 463 | 536 |
| pieces: delete + insert | 754 | 576 | 882 | 747 |
| tracker: get | 356 | 336 | 352 | 485 |
| tracker: insert, random | 539 | 393 | 487 | 438 |
| tracker: delete + insert | 501 | 589 | 697 | 750 |
| uint64: get | 259 | 158 | 357 | 302 |
| uint64: delete + insert | 451 | 331 | 596 | 657 |
| insert, ascending (pieces) | 117 | 69 | 142 | 127 |
| scan with keys, per entry | 6–8 | 4 | 3–5 | 2 |

It is mostly level with or ahead of the two classic B-trees. The exceptions
are scans that want every key, which it has to rebuild, and random inserts
of long keys in this run. The parent package is faster for short fixed-width
keys, where its inline words and SIMD search decide everything, and for
inserts.

## Tests

A differential test against a map and a sorted slice over five key shapes,
with the tree's invariants checked throughout, including that every recorded
shared length is exact; a fuzz target; and the same tests pass with nodes of
4 and 5 keys, which exercises every merge and rotation. The other value
layouts in `layout_test.go` are tested the same way.
