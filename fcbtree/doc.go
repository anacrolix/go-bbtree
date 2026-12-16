// Package fcbtree is an ordered map whose keys are byte strings, stored
// front coded: each key in a node omits the prefix it shares with the key
// before it.
//
// It is meant for composite keys. Rather than order entries with a
// comparison function that looks at one field after another, marshal the
// fields once into bytes that sort the same way, and let the tree compare
// bytes. Such keys share long prefixes with their neighbours, which is what
// the tree is built around: a node stores each shared prefix once, and a
// search uses the lengths of the shared prefixes to pass over most keys
// without reading them.
//
// Tree is the map from []byte keys. Map wraps it for a key type with a
// marshalling function, and keeps each key beside its value so that nothing
// is ever unmarshalled.
//
// It is a B+-tree: values are only in the leaves, in an array beside the
// leaf's keys, and the leaves are linked. Inner nodes hold separators, each
// the shortest byte string that divides two leaves.
package fcbtree
