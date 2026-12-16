package bench

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"unsafe"

	ajbtree "github.com/anacrolix/btree"
	"github.com/anacrolix/go-bbtree"
	"github.com/anacrolix/go-bbtree/fcbtree"
	tidwallbtree "github.com/tidwall/btree"
)

// Marshalled composite keys, as strings: fcbtree against the maps that
// take a string key.

func keyBytes(k string) []byte { return unsafe.Slice(unsafe.StringData(k), len(k)) }

func byteKeyImpls() []impl[string] {
	return []impl[string]{
		{"fcbtree", func() ops[string] {
			var m fcbtree.Tree[int]
			return ops[string]{
				set:    func(k string, v int) { m.Set(keyBytes(k), v) },
				get:    func(k string) (int, bool) { return m.Get(keyBytes(k)) },
				delete: func(k string) { m.Delete(keyBytes(k)) },
				scan: func() (n int) {
					for range m.All() {
						n++
					}
					return n
				},
			}
		}},
		{"bbtree", func() ops[string] {
			m := bbtree.New[string, int]()
			return ops[string]{
				set:    func(k string, v int) { m.Set(k, v) },
				get:    m.Get,
				delete: func(k string) { m.Delete(k) },
				scan: func() (n int) {
					for range m.All() {
						n++
					}
					return n
				},
			}
		}},
		{"tidwall", func() ops[string] {
			m := new(tidwallbtree.Map[string, int])
			return ops[string]{
				set:    func(k string, v int) { m.Set(k, v) },
				get:    m.Get,
				delete: func(k string) { m.Delete(k) },
				scan: func() (n int) {
					m.Scan(func(string, int) bool { n++; return true })
					return n
				},
			}
		}},
		{"anacrolix", func() ops[string] {
			m := ajbtree.MakeMap[string, int](cmp.Compare[string])
			return ops[string]{
				set:    func(k string, v int) { m.Upsert(k, v) },
				get:    m.Get,
				delete: func(k string) { m.Delete(k) },
				scan: func() (n int) {
					it := m.Iterator()
					for it.First(); it.Valid(); it.Next() {
						n++
					}
					return n
				},
			}
		}},
	}
}

var byteKeySets = map[string]func(r *rand.Rand, i int) []byte{
	// anacrolix/torrent's piece request order: priority, partial,
	// availability, piece index, infohash. 64 torrents.
	"pieces": func(r *rand.Rand, i int) []byte {
		k := []byte{^byte(r.Intn(2)), byte(r.Intn(2))}
		k = binary.BigEndian.AppendUint32(k, uint32(r.Intn(8))^(1<<31))
		k = binary.BigEndian.AppendUint32(k, uint32(i/64))
		var ih [20]byte
		ih[0], ih[19] = byte(i%64), byte(i%64*7)
		return append(k, ih[:]...)
	},
	// The tracker announce table: infohash, then announce URL. Eight
	// trackers a torrent.
	"tracker": func(r *rand.Rand, i int) []byte {
		var ih [20]byte
		rand.New(rand.NewSource(int64(i / 8))).Read(ih[:])
		return fmt.Appendf(ih[:], "udp://tracker%d.example.org:%d/announce", i%8, 6969+i%8)
	},
	"uint64": func(r *rand.Rand, i int) []byte {
		return binary.BigEndian.AppendUint64(nil, r.Uint64())
	},
}

func BenchmarkByteKeys(b *testing.B) {
	for _, set := range []string{"pieces", "tracker", "uint64"} {
		runImpls(b, set, []int{1_000, 100_000}, byteKeyImpls(), func(n int) (random, sorted []string) {
			r := rand.New(rand.NewSource(1))
			for i := range n {
				random = append(random, string(byteKeySets[set](r, i)))
			}
			sorted = slices.Clone(random)
			slices.Sort(sorted)
			if len(slices.Compact(slices.Clone(sorted))) != n {
				b.Fatal("duplicate keys")
			}
			r.Shuffle(n, func(i, j int) { random[i], random[j] = random[j], random[i] })
			return random, sorted
		})
	}
}
