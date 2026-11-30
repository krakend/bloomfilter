package bbloomfilter

import (
	"math/bits"
	"sync/atomic"
	"unsafe"

	"github.com/tmthrgd/go-bitset"
)

// bits are only set with atomic ors over aligned 64 bits words, so concurrent Add and Union never undo
// each other and the bitset only grows, as the g-set semantics require

var littleEndian = func() bool {
	x := uint16(1)
	return *(*byte)(unsafe.Pointer(&x)) == 1
}()

// the length is what gets serialized, so it stays as before. the capacity is padded to whole words
func newBits(m uint) bitset.Bitset {
	n := (m + 7) >> 3
	return make(bitset.Bitset, n, (n+7)&^7)
}

// gob decodes the bitset without the padding nor any alignment guarantee
func alignBits(b bitset.Bitset) bitset.Bitset {
	if len(b) == 0 || (cap(b)&7 == 0 && uintptr(unsafe.Pointer(&b[0]))&7 == 0) {
		return b
	}
	out := make(bitset.Bitset, len(b), (len(b)+7)&^7)
	copy(out, b)
	return out
}

func word(b bitset.Bitset, i uint) *uint64 {
	return (*uint64)(unsafe.Pointer(&b[:cap(b)][i&^7]))
}

func mask(bit uint) uint64 {
	i := (bit >> 3) & 7
	if !littleEndian {
		i = 7 - i
	}
	return 1 << (i<<3 + bit&7)
}

func setBit(b bitset.Bitset, bit uint) {
	atomic.OrUint64(word(b, bit>>3), mask(bit))
}

func isSet(b bitset.Bitset, bit uint) bool {
	return atomic.LoadUint64(word(b, bit>>3))&mask(bit) != 0
}

func union(dst, src bitset.Bitset) {
	for i := uint(0); i < uint(len(src)) && i < uint(len(dst)); i += 8 {
		if v := atomic.LoadUint64(word(src, i)); v != 0 {
			atomic.OrUint64(word(dst, i), v)
		}
	}
}

func count(b bitset.Bitset) uint {
	var c int
	for i := uint(0); i < uint(len(b)); i += 8 {
		c += bits.OnesCount64(atomic.LoadUint64(word(b, i)))
	}
	return uint(c)
}
