package bbloomfilter

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"sync/atomic"

	"github.com/tmthrgd/go-bitset"
)

var errBitsetSize = errors.New("bitset size does not match m")

// bits are only set with atomic ors, so concurrent Add and Union never undo each other and the
// bitset only grows, as the g-set semantics require
type words []atomic.Uint64

func newWords(m uint) words {
	return make(words, (m+63)>>6)
}

func (w words) set(bit uint) {
	w[bit>>6].Or(1 << (bit & 63))
}

func (w words) isSet(bit uint) bool {
	return w[bit>>6].Load()&(1<<(bit&63)) != 0
}

func (w words) union(src words) {
	for i := 0; i < len(w) && i < len(src); i++ {
		if v := src[i].Load(); v != 0 {
			w[i].Or(v)
		}
	}
}

func (w words) count() uint {
	var c int
	for i := range w {
		c += bits.OnesCount64(w[i].Load())
	}
	return uint(c)
}

// the wire format keeps the go-bitset layout (bit i in byte i/8) so nodes on older versions can read it
func (w words) bitset(m uint) bitset.Bitset {
	b := make(bitset.Bitset, len(w)*8)
	for i := range w {
		binary.LittleEndian.PutUint64(b[i*8:], w[i].Load())
	}
	return b[:(m+7)>>3]
}

func wordsFromBitset(b bitset.Bitset, m uint) (words, error) {
	if uint(len(b)) != (m+7)>>3 {
		return nil, errBitsetSize
	}
	w := newWords(m)
	full := len(b) >> 3
	for i := 0; i < full; i++ {
		w[i].Store(binary.LittleEndian.Uint64(b[i*8:]))
	}
	if full < len(w) {
		var last [8]byte
		copy(last[:], b[full*8:])
		w[full].Store(binary.LittleEndian.Uint64(last[:]))
	}
	return w, nil
}
