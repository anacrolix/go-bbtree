# Changelog

All notable changes to [anacrolix/go-bbtree](https://github.com/anacrolix/go-bbtree) are documented in this file.

## [v0.1.0] - 2026-12-10

First release: an ordered map for Go, ported from the single-threaded map of
[bbtree](https://github.com/XiangpengHao/bbtree). Experimental; the API may change.

Changes:

- `Map`, a B+-tree with small nodes and dense inline key prefixes searched with AVX2 or SSE2 on
  amd64 (pure Go elsewhere). It supports `Get`, `Set`, `Delete`, ordered iteration both ways, seeks
  and ranges, for `cmp.Ordered` keys (`New`), keys with a comparison function (`NewFunc`), and keys
  with a comparison plus an encoding (`NewInline`). Includes differential tests, fuzz targets and a
  benchmark module comparing it with tidwall/btree, anacrolix/btree and google/btree (`e5ead14`)
- `Map.Clone` returns a copy-on-write snapshot in constant time. A map and its clones may each be
  used from a different goroutine (`22823b4`, `21b7f05`)
- Deleting entries merges an underfull node with a sibling when the two fit, instead of repeatedly
  refilling it; cloning then deleting 100k entries went from 11.1 ms to 8.7 ms (`f81c64b`)
