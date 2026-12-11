package bbtree_test

import (
	"cmp"
	"fmt"

	"github.com/anacrolix/go-bbtree"
)

func Example() {
	m := bbtree.New[string, int]()
	m.Set("pear", 3)
	m.Set("apple", 1)
	m.Set("fig", 2)

	if v, ok := m.Get("fig"); ok {
		fmt.Println("fig:", v)
	}
	for k, v := range m.All() {
		fmt.Println(k, v)
	}
	// Output:
	// fig: 2
	// apple 1
	// fig 2
	// pear 3
}

func ExampleMap_Ascend() {
	m := bbtree.New[int, string]()
	for i := 10; i <= 50; i += 10 {
		m.Set(i, fmt.Sprint("v", i))
	}
	for k, v := range m.Ascend(25) {
		fmt.Println(k, v)
	}
	// Output:
	// 30 v30
	// 40 v40
	// 50 v50
}

func ExampleIter() {
	m := bbtree.New[int, string]()
	for i := 1; i <= 5; i++ {
		m.Set(i, "")
	}
	it := m.Iter()
	for ok := it.SeekLT(4); ok; ok = it.Prev() {
		fmt.Println(it.Key())
	}
	// Output:
	// 3
	// 2
	// 1
}

// A key of two fields, ordered by the first and then the second. Its
// encoding is the eight bytes of both, big-endian, so the map can search by
// inline keys and call the comparison only on ties.
func ExampleNewInline() {
	type orderKey struct{ customer, order uint32 }

	compare := func(a, b *orderKey) int {
		if c := cmp.Compare(a.customer, b.customer); c != 0 {
			return c
		}
		return cmp.Compare(a.order, b.order)
	}
	window := func(k *orderKey, offset int) uint64 {
		if offset >= 8 {
			return 0
		}
		return (uint64(k.customer)<<32 | uint64(k.order)) << (8 * uint(offset))
	}

	m := bbtree.NewInline[orderKey, string](compare, window)
	m.Set(orderKey{7, 2}, "second")
	m.Set(orderKey{7, 1}, "first")
	m.Set(orderKey{3, 9}, "other customer")
	for k, v := range m.Ascend(orderKey{customer: 7}) {
		fmt.Println(k.customer, k.order, v)
	}
	// Output:
	// 7 1 first
	// 7 2 second
}
