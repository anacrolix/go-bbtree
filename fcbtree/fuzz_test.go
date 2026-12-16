package fcbtree

import (
	"bytes"
	"testing"
)

// FuzzTree runs the operations an input encodes on a tree and on a
// reference, checks every answer and, at the end, the tree's invariants.
// Each operation is a byte for what to do, a byte for the key's length and
// shape, and the key.
func FuzzTree(f *testing.F) {
	f.Add([]byte("\xa0\x03abc\xa0\x02ab\xa0\x00\x00\x03abc\xf0\x01a\xfe\x02ab"))
	f.Add(bytes.Repeat([]byte("\xa0\x41k\xa0\x42kk\xa0\x81k\xa0\x82kj\x10\x41k"), 30))
	f.Fuzz(func(t *testing.T, data []byte) {
		var tr Tree[int]
		r := &ref{m: map[string]int{}}
		var long []byte
		for step := 0; len(data) >= 2; step++ {
			op, shape := int(data[0]), int(data[1])
			n := min(shape&15, len(data)-2)
			k := data[2 : 2+n]
			data = data[2+n:]
			// Keys behind one of three long prefixes share more than a
			// key can record.
			if p := shape >> 6; p != 0 {
				long = append(bytes.Repeat([]byte{byte(p)}, 200+40*p), k...)
				k = long
			}
			stepOp(t, &tr, r, k, op, 100, step)
		}
		same(t, &tr, r)
	})
}
