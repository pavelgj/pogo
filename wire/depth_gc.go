//go:build !tinygo

package wire

// maxDepth caps object/array nesting in the pure-Go decoder. Every decode
// path validates with the iterative skipValue before populating anything, so
// this also bounds the recursion of value/anyValue. Go's wasm stacks grow, so
// the limit only guards against pathological input; encoding/json uses 10000.
const maxDepth = 1000
