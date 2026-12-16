# go-bbtree

An ordered map for Go: a port of the single-threaded map of
[bbtree](https://github.com/XiangpengHao/bbtree), Xiangpeng Hao's Rust B-tree.

```go
m := bbtree.New[string, int]()
m.Set("pear", 3)
m.Set("apple", 1)

v, ok := m.Get("pear")

for k, v := range m.All() { ... }         // ascending
for k, v := range m.Ascend("b") { ... }   // from a key

it := m.Iter()
for ok := it.SeekLT("pear"); ok; ok = it.Prev() { ... }

snapshot := m.Clone()                     // O(1), copy-on-write
```

`New` takes any `cmp.Ordered` key type. `NewFunc` takes a comparison function,
and `NewInline` a comparison function plus an encoding, for keys such as
structs. A `Map` is not safe for concurrent use, but a map and its clones
may each be used from a different goroutine.

**Status: new and experimental.** It is tested (below) but has not been used
in anything. The API may change.

The [fcbtree](fcbtree) package is a different tree for a different job:
byte-string keys, front coded, for composite keys marshalled so that their
bytes sort as the keys do.

## How it works

These are bbtree's ideas; its
[write-up](https://bbtree.xiangpeng.systems/post) explains why each one
pays.

- **B+-tree of small nodes.** Values live only in leaves. A node holds up to
  48 entries.
- **Inline keys.** Each node keeps a dense array of a few bytes of every key:
  two for integers and floats, eight in leaves and four in internal nodes for
  strings. A search reads that array first and reads a key only when inline
  keys tie.
- **Prefix stripping.** A node's inline keys are taken past the bytes that
  all its keys must share, which is what the separators on either side of it
  share. No node stores those separators for this; a node stores only the
  prefix's length. Along the tree's edges, where a separator is missing, the
  map keeps the bytes every key shares instead.
- **Search by counting.** The position of a key in a node is the number of
  inline keys smaller than it. On amd64 that is one SIMD compare of all 48
  slots (AVX2, or SSE2 without it). Elsewhere it is three rounds of three
  compares that don't wait on each other. Neither branches on the data.
- **Appends skip the descent.** While inserts keep landing at the end of the
  rightmost leaf, they go straight there, and that leaf splits unevenly so
  ascending inserts fill leaves instead of halving them.
- **No parent or sibling pointers.** Operations that change the tree's shape,
  and iterators, keep the path they came down.

One thing here is not from bbtree:

- **Copy-on-write clones.** `Clone` takes constant time and shares every
  node. Each tree and each node carries an owner mark; a clone gives both
  trees new marks, and a tree copies any node that isn't its own on the way
  down to a change. The first change after a clone copies one path, three
  or four nodes; reads never check. The mark fits in padding the nodes
  already had.

## What differs from bbtree

- **Node sizes are fixed.** bbtree sizes each node kind per key and value
  type at compile time. Go can't size an array from a type parameter, so
  every node here has 48 slots whatever the types. Large values make large
  leaves.
- **Internal nodes keep their separator keys**, after everything a search
  normally reads. bbtree keeps them out of internal nodes altogether, as the
  "heads" of leaves, which exists partly so that keys need not be `Clone`.
  Go keys can always be copied.
- **Key types are recognised when the map is made**, not at compile time.
  The hot paths branch on the result.
- **No SIMD on arm64 yet.** bbtree has NEON; this falls back to the pure-Go
  search there. I had no arm64 machine to test assembly on.

- **Underfull nodes merge when they fit.** A node that falls below an eighth
  full merges with a sibling if the two fill no more than three quarters of
  a node, and otherwise shares entries with it evenly.

Not ported: the concurrent map, batched lookups, the allocator interface,
hash tags in leaves, file-backed and mmap'd maps, and sets. bbtree's `Clone`
copies the whole tree; here it is the copy-on-write one above.

## Benchmarks

Nanoseconds per operation, lowest of three runs; bold is the fastest in its
row. Intel Xeon at 2.1 GHz (a shared 2-core VM, so expect 10–20% noise), Go
1.24, values are `int`. The others are
[tidwall/btype](https://github.com/tidwall/btype) `Map`,
[tidwall/btree](https://github.com/tidwall/btree) `Map`,
[anacrolix/btree](https://github.com/anacrolix/btree) `Map` with
`cmp.Compare`, and [google/btree](https://github.com/google/btree) `BTreeG`
of degree 32.

**Random `uint64` keys**

| n | operation | this port | btype | tidwall | anacrolix | google |
|--:|---|--:|--:|--:|--:|--:|
| 1,000 | get | **30** | 35 | 62 | 99 | 79 |
| 1,000 | insert, random order | 64 | **48** | 90 | 110 | 97 |
| 1,000 | insert, ascending | **24** | 25 | 35 | 62 | 61 |
| 1,000 | delete + insert | 108 | **99** | 193 | 248 | 205 |
| 1,000 | scan, per entry | 2.8 | 2.3 | **2.1** | 2.4 | 3.5 |
| 100,000 | get | **84** | 99 | 208 | 222 | 214 |
| 100,000 | insert, random order | **122** | 129 | 215 | 224 | 231 |
| 100,000 | insert, ascending | **28** | 36 | 64 | 96 | 96 |
| 100,000 | delete + insert | **232** | 240 | 436 | 432 | 445 |
| 100,000 | scan, per entry | 3.7 | 3.4 | 3.2 | **2.8** | 4.4 |
| 1,000,000 | get | 200 | **187** | 383 | 394 | 414 |
| 1,000,000 | insert, random order | 189 | **187** | 329 | 333 | 382 |
| 1,000,000 | insert, ascending | **29** | 36 | 67 | 115 | 105 |
| 1,000,000 | delete + insert | **384** | 399 | 686 | 1073 | 1141 |
| 1,000,000 | scan, per entry | 4.7 | 4.1 | 4.3 | **2.8** | 5.6 |

**Dense `int` keys (0..n)**

| n | operation | this port | btype | tidwall | anacrolix | google |
|--:|---|--:|--:|--:|--:|--:|
| 1,000 | get | **31** | 34 | 63 | 102 | 81 |
| 1,000 | insert, random order | 68 | **47** | 86 | 104 | 102 |
| 1,000 | insert, ascending | 27 | **26** | 35 | 56 | 61 |
| 1,000 | delete + insert | 104 | **101** | 178 | 232 | 218 |
| 1,000 | scan, per entry | 2.8 | 2.3 | **1.9** | 2.3 | 3.6 |
| 100,000 | get | **90** | 97 | 187 | 224 | 217 |
| 100,000 | insert, random order | 130 | **120** | 208 | 229 | 235 |
| 100,000 | insert, ascending | **28** | 32 | 54 | 98 | 97 |
| 100,000 | delete + insert | **238** | 257 | 406 | 440 | 458 |
| 100,000 | scan, per entry | 3.6 | 3.3 | 2.9 | **2.4** | 4.5 |
| 1,000,000 | get | **173** | 178 | 358 | 427 | 494 |
| 1,000,000 | insert, random order | **184** | 190 | 332 | 368 | 397 |
| 1,000,000 | insert, ascending | **27** | 34 | 62 | 131 | 122 |
| 1,000,000 | delete + insert | **342** | 408 | 655 | 1094 | 1200 |
| 1,000,000 | scan, per entry | 4.5 | 3.9 | 4.4 | **2.8** | 6.0 |

**Path-like `string` keys (36 bytes, 27 shared)**

| n | operation | this port | btype | tidwall | anacrolix | google |
|--:|---|--:|--:|--:|--:|--:|
| 1,000 | get | **84** | 247 | 141 | 149 | 162 |
| 1,000 | insert, random order | **155** | 242 | 204 | 206 | 219 |
| 1,000 | insert, ascending | 77 | **41** | 93 | 93 | 138 |
| 1,000 | delete + insert | **225** | 474 | 378 | 396 | 381 |
| 1,000 | scan, per entry | 2.9 | 2.5 | **2.0** | 2.3 | 3.9 |
| 100,000 | get | **211** | 615 | 438 | 438 | 471 |
| 100,000 | insert, random order | **307** | 599 | 530 | 487 | 521 |
| 100,000 | insert, ascending | 75 | **71** | 168 | 174 | 214 |
| 100,000 | delete + insert | **454** | 1207 | 841 | 846 | 905 |
| 100,000 | scan, per entry | 4.1 | 4.3 | 3.5 | **2.3** | 5.8 |
| 1,000,000 | get | **514** | 1278 | 1076 | 1051 | 1241 |
| 1,000,000 | insert, random order | **542** | 1005 | 870 | 881 | 979 |
| 1,000,000 | insert, ascending | 87 | **65** | 178 | 192 | 215 |
| 1,000,000 | delete + insert | **950** | 1981 | 2022 | 2239 | 2162 |
| 1,000,000 | scan, per entry | 8.5 | 4.8 | 4.7 | **2.6** | 6.8 |

Memory, a million random `uint64` keys: 27.7 bytes per entry here, against
27.1 (btype), 24.7 (tidwall), 26.2 (anacrolix) and 24.8 (google).

Reading these:

- Against btype, the fastest of the others on integers, this is about
  level: ahead on lookups up to 100k entries and on ascending inserts at
  scale, level on lookups at a million, behind on random inserts into small
  maps.
- On string keys it is 1.7–2.1x faster than the best of the others at
  lookups and deletes, and 1.3–1.6x at random inserts. Ascending string
  inserts are slower than btype's.
- Scans are not a strength. anacrolix/btree's are fastest from 100k up, and
  the scan of a million strings here was the slowest of the five. Run on
  its own, without the delete benchmark before it, that scan took 5.4 ns per
  entry; I have not found out why the two differ.

Run them with `cd bench && go test -bench .`

### Clones

From [anacrolix/btree's benchmark suite](https://github.com/anacrolix/btree/tree/main/bench)
with this map added (the adapter is not in that repo), same machine, lowest
of three runs. anacrolix/btree and tidwall/btree clone lazily too; google's
adapter in that suite copies the whole tree, so it is left out.

| benchmark | n | this port | tidwall | anacrolix |
|---|--:|--:|--:|--:|
| clone, then one insert | 100 | 612 ns | **448 ns** | 514 ns |
| | 1,000 | 782 ns | **457 ns** | 1.1 µs |
| | 10,000 | 1.1 µs | **845 ns** | 2.3 µs |
| | 100,000 | 2.1 µs | **1.9 µs** | 3.4 µs |
| clone, then delete every key in order | 1,000 | 48 µs | **27 µs** | 35 µs |
| | 100,000 | 8.7 ms | **4.1 ms** | 5.3 ms |

A clone plus a write costs about what tidwall's does once the tree is
large, and more on small trees, where it copies a whole 896-byte leaf to
change one entry. Emptying a clone from the low end is about twice as slow
as tidwall: every leaf is copied once before it is emptied, and the nodes
along the tree's left edge, which have no lower separator to take a prefix
from, fall back to comparing keys for dense integers.

Adding clones did not measurably slow anything else: across the 45
benchmarks above, run before and after in alternation, the geometric mean
moved by +0.4%, well inside the run-to-run spread.

## Tests

- Differential tests drive a map and a sorted slice with the same random
  operations and require every answer to agree, checking all of the tree's
  invariants as they go: integers of every width, floats including NaN and
  ±0, strings (short, with long shared prefixes, with zero bytes, prefixes of
  one another), and keys with user comparisons and encodings.
- `FuzzUint64` and `FuzzString` do the same from fuzz inputs, checking
  invariants after every change, and clone as they go.
- Clone tests keep several clones changing independently and require each
  to hold exactly its own entries; another reads snapshots from other
  goroutines while the original changes, under the race detector.
- Every search routine is checked against a plain count.
- The tests pass on amd64, with `-tags purego` (no assembly), and on 32-bit
  x86; the CI workflow runs all three, and the clone tests under the race
  detector. arm64 and big-endian builds are
  vetted but have not been run.

I also checked the tests by breaking the code: 31 deliberate bugs, one at a
time. They caught 27; the other four do not change any result in the
states the tests can reach.

## Licence

Not chosen yet. bbtree itself is dual-licensed MIT or Apache-2.0. This port
was written from bbtree's design notes and shares no code with it.
