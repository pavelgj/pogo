//go:build tinygo

package wire

// maxDepth caps object/array nesting in the pure-Go decoder. TinyGo goroutine
// stacks are fixed (64KB on wasm) and overflowing one silently corrupts
// memory, so deeper input is rejected with an error instead. Nested structs
// overflow at roughly 130 levels with -opt=1 (dev builds) and 250 with -opt=z;
// 64 leaves room for the caller's frames.
const maxDepth = 64
