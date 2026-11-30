package bbloomfilter

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"unsafe"

	"github.com/tmthrgd/go-bitset"
)

func TestBits_matchBitset(t *testing.T) {
	for _, m := range []uint{1, 7, 8, 9, 20, 63, 64, 65, 1000, 4097} {
		t.Run(fmt.Sprintf("m=%d", m), func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(m)))
			want, b := bitset.New(m), newBits(m)
			if len(b) != len(want) {
				t.Fatalf("unexpected length. have: %d, want: %d", len(b), len(want))
			}
			if c := cap(b); c&7 != 0 || c < len(b) {
				t.Errorf("capacity %d is not a multiple of 8 covering the length %d", c, len(b))
			}

			for i := uint(0); i < m/2+1; i++ {
				x := uint(r.Intn(int(m)))
				want.Set(x)
				setBit(b, x)
			}
			if !bytes.Equal(b, want) {
				t.Errorf("unexpected bytes after set. have: %v, want: %v", b, want)
			}
			n := uint(0)
			for x := uint(0); x < m; x++ {
				if want.IsSet(x) {
					n++
				}
			}
			if c := count(b); c != n {
				t.Errorf("unexpected count. have: %d, want: %d", c, n)
			}
			for x := uint(0); x < m; x++ {
				if isSet(b, x) != want.IsSet(x) {
					t.Errorf("unexpected bit %d. have: %v, want: %v", x, isSet(b, x), want.IsSet(x))
				}
			}

			src, other := newBits(m), bitset.New(m)
			for i := uint(0); i < m/2+1; i++ {
				x := uint(r.Intn(int(m)))
				other.Set(x)
				setBit(src, x)
			}
			want.Union(want, other)
			union(b, src)
			if !bytes.Equal(b, want) {
				t.Errorf("unexpected bytes after union. have: %v, want: %v", b, want)
			}
		})
	}
}

func TestAlignBits(t *testing.T) {
	buf := make([]byte, 33)
	misaligned := bitset.Bitset(buf[1:17:25])
	misaligned[0] = 1

	old := bitset.New(1001)
	old.Set(0)
	old.Set(1000)
	enc := new(bytes.Buffer)
	if err := gob.NewEncoder(enc).Encode(old); err != nil {
		t.Fatalf("encoding the bitset: %s", err)
	}
	var decoded bitset.Bitset
	if err := gob.NewDecoder(enc).Decode(&decoded); err != nil {
		t.Fatalf("decoding the bitset: %s", err)
	}

	aligned := newBits(100)
	aligned[3] = 1

	for _, tc := range []struct {
		name string
		in   bitset.Bitset
		same bool
	}{
		{name: "empty", in: bitset.Bitset{}, same: true},
		{name: "aligned", in: aligned, same: true},
		{name: "short capacity", in: make(bitset.Bitset, 13)},
		{name: "misaligned", in: misaligned},
		{name: "gob decoded", in: decoded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := append(bitset.Bitset{}, tc.in...)
			b := alignBits(tc.in)
			if !bytes.Equal(b, want) {
				t.Errorf("unexpected bytes. have: %v, want: %v", b, want)
			}
			if len(b) == 0 {
				return
			}
			if same := &b[0] == &tc.in[0]; same != tc.same {
				t.Errorf("unexpected reuse of the input. have: %v, want: %v", same, tc.same)
			}
			if c := cap(b); c&7 != 0 {
				t.Errorf("capacity %d is not a multiple of 8", c)
			}
			if p := uintptr(unsafe.Pointer(&b[0])); p&7 != 0 {
				t.Errorf("first byte at %#x is not 8 bytes aligned", p)
			}

			last := uint(len(b))*8 - 1
			setBit(b, last)
			if !isSet(b, last) {
				t.Errorf("bit %d not set", last)
			}
			if !tc.same && tc.in[len(tc.in)-1] != want[len(want)-1] {
				t.Error("setting a bit changed the input")
			}
		})
	}
}

// writers share every word, so a non atomic read-modify-write loses bits
func TestBits_concurrentSetAndUnion(t *testing.T) {
	const (
		m       = 1 << 12
		workers = 8
	)
	src := newBits(m)
	for x := uint(1); x < m; x += 2 {
		setBit(src, x)
	}

	for round := 0; round < 500; round++ {
		b := newBits(m)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for w := uint(0); w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for x := 2 * w; x < m; x += 2 * workers {
					setBit(b, x)
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			union(b, src)
		}()
		close(start)
		wg.Wait()

		if c := count(b); c != m {
			t.Errorf("round %d: unexpected count. have: %d, want: %d", round, c, m)
			return
		}
	}
}
