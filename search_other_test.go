//go:build !amd64 || purego

package bbtree

var searchVariants map[string]func(*[slots]uint16, uint16) int
