package bbloomfilter

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math/rand"
	"sync"
	"testing"

	"github.com/tmthrgd/go-bitset"

	"github.com/krakend/bloomfilter/v3/testutils"
)

func TestWords_matchBitset(t *testing.T) {
	for _, m := range []uint{1, 7, 8, 9, 20, 63, 64, 65, 1000, 4097} {
		t.Run(fmt.Sprintf("m=%d", m), func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(m))) // skipcq: GSC-G404 deterministic test data
			want, w := bitset.New(m), newWords(m)
			for i := uint(0); i < m/2+1; i++ {
				x := uint(r.Intn(int(m)))
				want.Set(x)
				w.set(x)
			}
			if b := w.bitset(m); !bytes.Equal(b, want) {
				t.Errorf("unexpected bytes after set. have: %v, want: %v", b, want)
			}
			n := uint(0)
			for x := uint(0); x < m; x++ {
				if want.IsSet(x) {
					n++
				}
				if w.isSet(x) != want.IsSet(x) {
					t.Errorf("unexpected bit %d. have: %v, want: %v", x, w.isSet(x), want.IsSet(x))
				}
			}
			if c := w.count(); c != n {
				t.Errorf("unexpected count. have: %d, want: %d", c, n)
			}

			src, other := newWords(m), bitset.New(m)
			for i := uint(0); i < m/2+1; i++ {
				x := uint(r.Intn(int(m)))
				other.Set(x)
				src.set(x)
			}
			want.Union(want, other)
			w.union(src)
			if b := w.bitset(m); !bytes.Equal(b, want) {
				t.Errorf("unexpected bytes after union. have: %v, want: %v", b, want)
			}
		})
	}
}

func TestWordsFromBitset(t *testing.T) {
	old := bitset.New(1001)
	old.Set(0)
	old.Set(1000)
	buf := new(bytes.Buffer)
	if err := gob.NewEncoder(buf).Encode(old); err != nil {
		t.Fatalf("encoding the bitset: %s", err)
	}
	var decoded bitset.Bitset
	if err := gob.NewDecoder(buf).Decode(&decoded); err != nil {
		t.Fatalf("decoding the bitset: %s", err)
	}

	for _, tc := range []struct {
		name string
		in   bitset.Bitset
		m    uint
		err  error
	}{
		{name: "empty", in: bitset.Bitset{}, m: 0},
		{name: "partial word", in: bitset.Bitset{1, 2, 3}, m: 20},
		{name: "decoded from an older node", in: decoded, m: 1001},
		{name: "too short", in: make(bitset.Bitset, 3), m: 64, err: errBitsetSize},
		{name: "too long", in: make(bitset.Bitset, 9), m: 64, err: errBitsetSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := wordsFromBitset(tc.in, tc.m)
			if err != tc.err {
				t.Fatalf("unexpected error. have: %v, want: %v", err, tc.err)
			}
			if err != nil {
				return
			}
			if b := w.bitset(tc.m); !bytes.Equal(b, tc.in) {
				t.Errorf("unexpected bytes. have: %v, want: %v", b, tc.in)
			}
		})
	}
}

// writers share every word, so a non atomic read-modify-write loses bits
func TestWords_concurrentSetAndUnion(t *testing.T) {
	const (
		m       = 1 << 12
		workers = 8
	)
	src := newWords(m)
	for x := uint(1); x < m; x += 2 {
		src.set(x)
	}

	for round := 0; round < 500; round++ {
		w := newWords(m)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := uint(0); i < workers; i++ {
			wg.Add(1)
			go func(i uint) {
				defer wg.Done()
				<-start
				for x := 2 * i; x < m; x += 2 * workers {
					w.set(x)
				}
			}(i)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w.union(src)
		}()
		close(start)
		wg.Wait()

		if c := w.count(); c != m {
			t.Errorf("round %d: unexpected count. have: %d, want: %d", round, c, m)
			return
		}
	}
}

// the race detector flags a serialization that reads the bits while they are being set
func TestBloomfilter_marshalWhileAdding(t *testing.T) {
	b := New(testutils.TestCfg)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			b.Add([]byte(fmt.Sprint(i)))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if _, err := b.MarshalBinary(); err != nil {
				t.Errorf("marshalling: %s", err)
				return
			}
		}
	}()
	wg.Wait()

	data, err := b.MarshalBinary()
	if err != nil {
		t.Fatalf("marshalling: %s", err)
	}
	other := new(Bloomfilter)
	if err := other.UnmarshalBinary(data); err != nil {
		t.Fatalf("unmarshalling: %s", err)
	}
	for i := 0; i < 1000; i++ {
		if !other.Check([]byte(fmt.Sprint(i))) {
			t.Errorf("element %d missing after a round trip", i)
			return
		}
	}
}
