package bbtree

import (
	"cmp"
	"encoding/binary"
	"math"
	"math/bits"
	"reflect"
	"unsafe"
)

// maxPrefix is the most bytes of a key's encoding a node skips. It is a
// multiple of 8 so that prefixes are compared a window at a time.
const maxPrefix = 40

// class says how a key type is encoded.
type class uint8

const (
	// classFunc keys are compared by a user function. They have inline keys
	// only if the user also gave a window function.
	classFunc class = iota
	// classWord keys (integers and floats) encode to one 64-bit word whose
	// unsigned order is the keys' order, and whose equality is theirs.
	classWord
	// classString keys encode to their own bytes.
	classString
)

// wordKind says how a classWord key becomes its word.
type wordKind uint8

const (
	wordUnsigned wordKind = iota
	wordSigned
	wordFloat
)

// codec turns keys of type K into windows of an order-preserving encoding
// and compares them. It is the port's counterpart of bbtree's InlineKey
// trait and its Auto strategy, which recognises standard key types: Go has
// no specialisation either, so the key type is recognised once, when the map
// is made, and the hot paths switch on the result.
//
// The encoding of a key is a string of bytes, zero past its end, such that
// if two keys' encodings differ, they order as the keys do. Keys whose
// encodings are equal are ordered by compare.
type codec[K any] struct {
	class class
	kind  wordKind
	size  uint8 // bytes of a classWord key
	// plain is set for 64-bit integer keys, the common case, whose word is
	// the key itself with flip's bits flipped.
	plain bool
	flip  uint64
	cmp   func(a, b *K) int
	win   func(k *K, offset int) uint64
}

// probe is a key being searched for, with what the codec precomputes of it.
type probe[K any] struct {
	k *K
	e uint64 // the key's word, for classWord
}

func orderedCodec[K cmp.Ordered]() codec[K] {
	var zero K
	t := reflect.TypeOf(zero)
	c := codec[K]{size: uint8(t.Size())}
	switch t.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		c.class, c.kind = classWord, wordUnsigned
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		c.class, c.kind = classWord, wordSigned
	case reflect.Float32, reflect.Float64:
		c.class, c.kind = classWord, wordFloat
	case reflect.String:
		c.class = classString
	default:
		panic("bbtree: unsupported ordered key type " + t.String())
	}
	if c.class == classWord && c.size == 8 && c.kind != wordFloat {
		c.plain = true
		if c.kind == wordSigned {
			c.flip = 1 << 63
		}
	}
	return c
}

// word returns the word of a classWord key.
func (c *codec[K]) word(k *K) uint64 {
	if c.plain {
		return *(*uint64)(unsafe.Pointer(k)) ^ c.flip
	}
	return c.wordOf(k)
}

func (c *codec[K]) wordOf(k *K) uint64 {
	var u uint64
	switch c.size {
	case 8:
		u = *(*uint64)(unsafe.Pointer(k))
	case 4:
		u = uint64(*(*uint32)(unsafe.Pointer(k)))
	case 2:
		u = uint64(*(*uint16)(unsafe.Pointer(k)))
	default:
		u = uint64(*(*uint8)(unsafe.Pointer(k)))
	}
	switch c.kind {
	case wordSigned:
		// Flip the sign bit, at the key's own width: negative keys then sort
		// first. Narrow keys stay zero-extended, and the zero bytes above
		// them are a prefix every key shares.
		u ^= 1 << (uint(c.size)*8 - 1)
	case wordFloat:
		u = c.floatWord(u)
	}
	return u
}

// floatWord maps a float's bits to a word ordered as cmp.Compare orders
// floats: NaNs first and equal to each other, then -Inf up to +Inf, with -0
// equal to +0.
func (c *codec[K]) floatWord(u uint64) uint64 {
	if c.size == 4 {
		f := math.Float32frombits(uint32(u))
		if f != f {
			return 0
		}
		if f == 0 {
			return 1 << 31
		}
		if u&(1<<31) != 0 {
			return uint64(^uint32(u))
		}
		return u | 1<<31
	}
	f := math.Float64frombits(u)
	if f != f {
		return 0
	}
	if f == 0 {
		return 1 << 63
	}
	if u&(1<<63) != 0 {
		return ^u
	}
	return u | 1<<63
}

func (c *codec[K]) probe(k *K) probe[K] {
	p := probe[K]{k: k}
	if c.class == classWord {
		p.e = c.word(k)
	}
	return p
}

// window returns bytes offset..offset+8 of the probe's encoding, big-endian,
// zero past the encoding's end.
func (c *codec[K]) window(p *probe[K], offset int) uint64 {
	switch c.class {
	case classWord:
		// A shift by 64 bits or more gives zero, the bytes past the word.
		return p.e << (uint(offset) * 8)
	case classString:
		return stringWindow(*(*string)(unsafe.Pointer(p.k)), offset)
	default:
		if c.win == nil {
			return 0
		}
		return c.win(noescape(p.k), offset)
	}
}

// compare orders the probe against a stored key.
func (c *codec[K]) compare(p *probe[K], k *K) int {
	switch c.class {
	case classWord:
		return cmp.Compare(p.e, c.word(k))
	case classString:
		return cmp.Compare(*(*string)(unsafe.Pointer(p.k)), *(*string)(unsafe.Pointer(k)))
	default:
		return c.cmp(noescape(p.k), noescape(k))
	}
}

// commonPrefix returns how many leading bytes the encodings of a and b
// share, at most maxPrefix.
func (c *codec[K]) commonPrefix(a, b *K) int {
	pa, pb := c.probe(a), c.probe(b)
	for off := 0; off < maxPrefix; off += 8 {
		if x := c.window(&pa, off) ^ c.window(&pb, off); x != 0 {
			return off + bits.LeadingZeros64(x)/8
		}
	}
	return maxPrefix
}

// stringWindow returns bytes offset..offset+8 of s, big-endian, zero past
// its end.
func stringWindow(s string, offset int) uint64 {
	if offset+8 <= len(s) {
		b := unsafe.Slice(unsafe.StringData(s), len(s))
		return binary.BigEndian.Uint64(b[offset:])
	}
	var w uint64
	for i := offset; i < len(s); i++ {
		w |= uint64(s[i]) << (56 - 8*uint(i-offset))
	}
	return w
}

// noescape hides a pointer from escape analysis, as the runtime's noescape
// does. The compare and window functions of NewFunc and NewInline are
// called through function values, so without it the compiler must assume
// they keep the keys passed to them, and moves to the heap every key that
// Get, Set or Delete is given. They are documented not to keep them.
//
//go:nosplit
func noescape[T any](p *T) *T {
	x := uintptr(unsafe.Pointer(p))
	return *(**T)(unsafe.Pointer(&x))
}
