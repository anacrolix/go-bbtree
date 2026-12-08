package bbtree

import (
	"cmp"
	"encoding/binary"
	"maps"
	"slices"
	"testing"
)

// fuzzOps runs the operations a fuzz input encodes on a map and on a plain
// Go map, checks every answer and, after every change, the tree's
// invariants. next cuts one key off the front of the input.
//
// One operation clones the map. The clone, or the original, is then left
// alone as a snapshot while the other goes on changing, and must still hold
// what it held when the next clone is taken and at the end.
func fuzzOps[K cmp.Ordered](t *testing.T, data []byte, next func([]byte) (K, []byte, bool)) {
	m, ref := New[K, int](), map[K]int{}
	var snap *Map[K, int]
	var snapRef map[K]int
	same := func(what string, m *Map[K, int], ref map[K]int) {
		t.Helper()
		if err := m.check(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		keys := make([]K, 0, len(ref))
		for k := range ref {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		i := 0
		for k, v := range m.All() {
			if i >= len(keys) || k != keys[i] || v != ref[k] {
				t.Fatalf("%s: scan entry %d is %v:%v", what, i, k, v)
			}
			i++
		}
		if i != len(keys) || m.Len() != len(keys) {
			t.Fatalf("%s: scanned %d entries, Len %d, want %d", what, i, m.Len(), len(keys))
		}
	}
	for step := 0; len(data) > 0; step++ {
		op := data[0]
		k, rest, ok := next(data[1:])
		if !ok {
			break
		}
		data = rest
		switch op % 8 {
		case 7:
			if snap != nil {
				same("snapshot", snap, snapRef)
			}
			snap, snapRef = m.Clone(), maps.Clone(ref)
			if op&8 != 0 {
				// Go on with the clone, and keep the original.
				m, snap = snap, m
			}
		case 0, 1, 2:
			old, replaced := m.Set(k, step)
			wantOld, wantReplaced := ref[k]
			ref[k] = step
			if replaced != wantReplaced || old != wantOld {
				t.Fatalf("Set(%v) = %v, %v; want %v, %v", k, old, replaced, wantOld, wantReplaced)
			}
		case 3, 4:
			old, removed := m.Delete(k)
			wantOld, wantRemoved := ref[k]
			delete(ref, k)
			if removed != wantRemoved || old != wantOld {
				t.Fatalf("Delete(%v) = %v, %v; want %v, %v", k, old, removed, wantOld, wantRemoved)
			}
		default:
			v, ok := m.Get(k)
			want, wantOk := ref[k]
			if ok != wantOk || v != want {
				t.Fatalf("Get(%v) = %v, %v; want %v, %v", k, v, ok, want, wantOk)
			}
			// The first entry at or after k.
			var ceil K
			found := false
			for rk := range ref {
				if rk >= k && (!found || rk < ceil) {
					ceil, found = rk, true
				}
			}
			it := m.Iter()
			if it.Seek(k) != found || found && it.Key() != ceil {
				t.Fatalf("Seek(%v) found %v, want %v %v", k, it.Valid(), ceil, found)
			}
		}
		if err := m.check(); err != nil {
			t.Fatalf("after step %d: %v", step, err)
		}
	}
	same("map", m, ref)
	if snap != nil {
		same("snapshot", snap, snapRef)
	}
}

func FuzzUint64(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 0, 9, 9, 9, 9, 9, 9, 9, 9})
	f.Add([]byte{0, 0, 0, 1, 7, 0, 0, 0, 1, 0, 0, 2, 15, 0, 0, 0, 3, 0, 0, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzOps(t, data, func(b []byte) (uint64, []byte, bool) {
			if len(b) < 3 {
				return 0, nil, false
			}
			// A shape byte keeps keys colliding and clustering: two bytes
			// of the key placed at a chosen byte offset, over a chosen
			// base.
			shape, v := b[0], uint64(binary.BigEndian.Uint16(b[1:]))
			k := v << (8 * uint(shape&7))
			if shape&8 != 0 {
				k |= 0xA5A5A5A5A5A5A5A5 &^ (0xFFFF << (8 * uint(shape&7)))
			}
			return k, b[3:], true
		})
	})
}

func FuzzString(f *testing.F) {
	f.Add([]byte("\x00\x03abc\x00\x02ab\x02\x03abc\x03\x01a"))
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzOps(t, data, func(b []byte) (string, []byte, bool) {
			if len(b) < 1 {
				return "", nil, false
			}
			// Short keys over a tiny alphabet, optionally behind a long
			// shared prefix: ties, prefixes of one another, zero bytes.
			n := int(b[0] & 7)
			long := b[0]&8 != 0
			if len(b) < 1+n {
				return "", nil, false
			}
			key := make([]byte, n)
			for i, c := range b[1 : 1+n] {
				key[i] = c & 3
			}
			s := string(key)
			if long {
				s = "a-prefix-that-is-longer-than-forty-bytes-in-all/" + s
			}
			return s, b[1+n:], true
		})
	})
}
