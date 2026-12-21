package sequence

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"spixr/internal/scan"
)

func makeEntries(n int) []scan.Entry {
	entries := make([]scan.Entry, n)
	for i := range entries {
		name := fmt.Sprintf("img%02d.jpg", i)
		entries[i] = scan.Entry{
			Path:    "/pics/" + name,
			Name:    name,
			Size:    int64(100 + i),
			ModTime: time.Unix(1700000000+int64(i), 0),
		}
	}
	return entries
}

func cloneEntries(entries []scan.Entry) []scan.Entry {
	return append([]scan.Entry(nil), entries...)
}

func sameEntry(a, b scan.Entry) bool {
	return a.Path == b.Path && a.Name == b.Name && a.Size == b.Size && a.ModTime.Equal(b.ModTime)
}

// checkInvariants verifies the internal consistency of a Sequence.
func checkInvariants(t *testing.T, s *Sequence, wantLen int) {
	t.Helper()
	if s.Len() != wantLen {
		t.Fatalf("Len() = %d, want %d", s.Len(), wantLen)
	}
	if wantLen == 0 {
		if cur, ok := s.Current(); ok || cur != (scan.Entry{}) {
			t.Fatalf("empty Current() = %+v, %v; want zero,false", cur, ok)
		}
		if got := s.Index(); got != -1 {
			t.Fatalf("empty Index() = %d, want -1", got)
		}
		return
	}

	cur, ok := s.Current()
	if !ok {
		t.Fatalf("Current() ok=false on non-empty sequence")
	}
	idx := s.Index()
	if idx < 0 || idx >= wantLen {
		t.Fatalf("Index() = %d, want in [0,%d)", idx, wantLen)
	}
	if !sameEntry(cur, s.entries[idx]) {
		t.Fatalf("Current() = %+v, not entries[Index()=%d] = %+v", cur, idx, s.entries[idx])
	}

	if s.mode == Random {
		if len(s.history) == 0 {
			t.Fatalf("random history is empty")
		}
		if s.cursor < 0 || s.cursor >= len(s.history) {
			t.Fatalf("cursor %d out of range for history len %d", s.cursor, len(s.history))
		}
		if s.history[s.cursor] != idx {
			t.Fatalf("history[cursor] = %d, Index() = %d", s.history[s.cursor], idx)
		}
		for i, h := range s.history {
			if h < 0 || h >= wantLen {
				t.Fatalf("history[%d] = %d out of range [0,%d)", i, h, wantLen)
			}
			if wantLen > 1 && i > 0 && s.history[i-1] == h {
				t.Fatalf("history has consecutive duplicate %d at %d", h, i)
			}
		}
		seenBag := make(map[int]bool, len(s.bag))
		for i, b := range s.bag {
			if b < 0 || b >= wantLen {
				t.Fatalf("bag[%d] = %d out of range [0,%d)", i, b, wantLen)
			}
			if seenBag[b] {
				t.Fatalf("bag contains duplicate index %d", b)
			}
			seenBag[b] = true
		}
		if len(s.bag) > wantLen {
			t.Fatalf("bag length %d exceeds n %d", len(s.bag), wantLen)
		}
	} else if s.orderedIdx != idx {
		t.Fatalf("orderedIdx = %d, Index() = %d", s.orderedIdx, idx)
	}
}

// checkFreshCycleStart verifies that idx is current and that the random state
// is a fresh cycle with all other entries in the bag.
func checkFreshCycleStart(t *testing.T, s *Sequence, idx int) {
	t.Helper()
	n := s.Len()
	if s.mode != Random {
		t.Fatalf("checkFreshCycleStart called in mode %v", s.mode)
	}
	if s.Index() != idx {
		t.Fatalf("Index() = %d, want %d", s.Index(), idx)
	}
	if cur, ok := s.Current(); !ok || !sameEntry(cur, s.entries[idx]) {
		t.Fatalf("Current() = %+v, %v; want entries[%d]", cur, ok, idx)
	}
	if len(s.history) != 1 || s.cursor != 0 || s.history[0] != idx {
		t.Fatalf("random history not reset: history=%v cursor=%d, want [%d] cursor 0", s.history, s.cursor, idx)
	}
	if len(s.bag) != n-1 {
		t.Fatalf("bag length = %d, want %d", len(s.bag), n-1)
	}
	seen := make(map[int]bool, n)
	seen[idx] = true
	for _, b := range s.bag {
		if b < 0 || b >= n || seen[b] {
			t.Fatalf("bag = %v is not the set of all entries except %d", s.bag, idx)
		}
		seen[b] = true
	}
	for i := 0; i < n; i++ {
		if !seen[i] {
			t.Fatalf("bag = %v is missing index %d", s.bag, i)
		}
	}
	checkInvariants(t, s, n)
}

// consumeRandomCycle assumes the current entry is the first item of a cycle,
// calls Next n-1 times, checks that the cycle is a permutation of all entries,
// and returns the indices in the order visited.
func consumeRandomCycle(t *testing.T, s *Sequence, n int) []int {
	t.Helper()
	order := make([]int, 0, n)
	first := s.Index()
	if first < 0 || first >= n {
		t.Fatalf("invalid starting index %d", first)
	}
	order = append(order, first)
	seen := make([]bool, n)
	seen[first] = true
	for i := 1; i < n; i++ {
		e, ok := s.Next()
		if !ok {
			t.Fatalf("Next failed mid-cycle at step %d (n=%d)", i, n)
		}
		idx := s.Index()
		if !sameEntry(e, s.entries[idx]) {
			t.Fatalf("Next returned %+v but Index()=%d points at %+v", e, idx, s.entries[idx])
		}
		if seen[idx] {
			t.Fatalf("cycle repeated index %d in %v", idx, order)
		}
		seen[idx] = true
		order = append(order, idx)
	}
	for i, v := range seen {
		if !v {
			t.Fatalf("cycle %v missed index %d", order, i)
		}
	}
	if len(s.bag) != 0 {
		t.Fatalf("bag should be empty at end of cycle, got %v", s.bag)
	}
	return order
}

func TestOrderedNavigation(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	entries := makeEntries(3)

	t.Run("wrap on", func(t *testing.T) {
		s := New(entries, Ordered, true, rng)
		if s.Mode() != Ordered || !s.Wrap() || s.Len() != 3 {
			t.Fatalf("initial state mode=%v wrap=%v len=%d", s.Mode(), s.Wrap(), s.Len())
		}
		checkInvariants(t, s, 3)
		if cur, ok := s.Current(); !ok || !sameEntry(cur, entries[0]) || s.Index() != 0 {
			t.Fatalf("initial current = %+v,%v idx=%d", cur, ok, s.Index())
		}

		for _, want := range []int{1, 2, 0} {
			e, ok := s.Next()
			if !ok || s.Index() != want || !sameEntry(e, entries[want]) {
				t.Fatalf("Next -> %+v,%v idx=%d; want idx %d", e, ok, s.Index(), want)
			}
		}
		for _, want := range []int{2, 1, 0, 2} {
			e, ok := s.Prev()
			if !ok || s.Index() != want || !sameEntry(e, entries[want]) {
				t.Fatalf("Prev -> %+v,%v idx=%d; want idx %d", e, ok, s.Index(), want)
			}
		}

		if e, ok := s.First(); !ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
			t.Fatalf("First -> %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Last(); !ok || s.Index() != 2 || !sameEntry(e, entries[2]) {
			t.Fatalf("Last -> %+v,%v idx=%d", e, ok, s.Index())
		}
		if !s.SelectPath("/pics/img01.jpg") || s.Index() != 1 {
			t.Fatalf("SelectPath exact failed; idx=%d", s.Index())
		}
		if !s.SelectPath("/pics/./img02.jpg") || s.Index() != 2 {
			t.Fatalf("SelectPath clean variant failed; idx=%d", s.Index())
		}
		if s.SelectPath("/pics/missing.jpg") || s.Index() != 2 {
			t.Fatalf("SelectPath missing should fail and leave current")
		}
		checkInvariants(t, s, 3)
	})

	t.Run("wrap off", func(t *testing.T) {
		s := New(entries, Ordered, false, rng)
		if e, ok := s.Prev(); ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
			t.Fatalf("Prev at start with wrap off = %+v,%v idx=%d", e, ok, s.Index())
		}
		for _, want := range []int{1, 2} {
			if e, ok := s.Next(); !ok || s.Index() != want || !sameEntry(e, entries[want]) {
				t.Fatalf("Next -> %+v,%v idx=%d; want %d", e, ok, s.Index(), want)
			}
		}
		if e, ok := s.Next(); ok || s.Index() != 2 || !sameEntry(e, entries[2]) {
			t.Fatalf("Next at end with wrap off = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Prev(); !ok || s.Index() != 1 || !sameEntry(e, entries[1]) {
			t.Fatalf("Prev from end = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.First(); !ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
			t.Fatalf("First = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Prev(); ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
			t.Fatalf("Prev at start with wrap off = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Last(); !ok || s.Index() != 2 || !sameEntry(e, entries[2]) {
			t.Fatalf("Last = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Next(); ok || s.Index() != 2 || !sameEntry(e, entries[2]) {
			t.Fatalf("Next at end with wrap off = %+v,%v idx=%d", e, ok, s.Index())
		}
		checkInvariants(t, s, 3)
	})

	t.Run("single entry", func(t *testing.T) {
		one := makeEntries(1)
		for _, wrap := range []bool{false, true} {
			s := New(one, Ordered, wrap, rng)
			checkInvariants(t, s, 1)
			if cur, ok := s.Current(); !ok || !sameEntry(cur, one[0]) || s.Index() != 0 {
				t.Fatalf("Current = %+v,%v idx=%d", cur, ok, s.Index())
			}
			if e, ok := s.Next(); ok || !sameEntry(e, one[0]) {
				t.Fatalf("n=1 Next = %+v,%v; want current,false", e, ok)
			}
			if e, ok := s.Prev(); ok || !sameEntry(e, one[0]) {
				t.Fatalf("n=1 Prev = %+v,%v; want current,false", e, ok)
			}
			if e, ok := s.First(); !ok || !sameEntry(e, one[0]) {
				t.Fatalf("n=1 First = %+v,%v", e, ok)
			}
			if e, ok := s.Last(); !ok || !sameEntry(e, one[0]) {
				t.Fatalf("n=1 Last = %+v,%v", e, ok)
			}
			if !s.SelectPath(one[0].Path) || s.Index() != 0 {
				t.Fatalf("n=1 SelectPath failed")
			}
		}
	})

	t.Run("empty", func(t *testing.T) {
		for _, mode := range []Mode{Ordered, Random} {
			s := New(nil, mode, true, rng)
			checkInvariants(t, s, 0)
			if s.Mode() != mode || !s.Wrap() || s.Len() != 0 {
				t.Fatalf("empty initial state mode=%v wrap=%v len=%d", s.Mode(), s.Wrap(), s.Len())
			}
			if e, ok := s.Next(); ok || e != (scan.Entry{}) {
				t.Fatalf("empty Next = %+v,%v", e, ok)
			}
			if e, ok := s.Prev(); ok || e != (scan.Entry{}) {
				t.Fatalf("empty Prev = %+v,%v", e, ok)
			}
			if e, ok := s.First(); ok || e != (scan.Entry{}) {
				t.Fatalf("empty First = %+v,%v", e, ok)
			}
			if e, ok := s.Last(); ok || e != (scan.Entry{}) {
				t.Fatalf("empty Last = %+v,%v", e, ok)
			}
			if s.SelectPath("/pics/img00.jpg") {
				t.Fatal("empty SelectPath should return false")
			}
			if e, ok := s.SetMode(Ordered); ok || e != (scan.Entry{}) {
				t.Fatalf("empty SetMode(Ordered) = %+v,%v", e, ok)
			}
			if e, ok := s.SetMode(Random); ok || e != (scan.Entry{}) {
				t.Fatalf("empty SetMode(Random) = %+v,%v", e, ok)
			}
			if s.Mode() != mode {
				t.Fatalf("empty SetMode changed mode from %v to %v", mode, s.Mode())
			}
		}
	})
}

func TestRandomBasics(t *testing.T) {
	entries := makeEntries(4)

	for _, wrap := range []bool{false, true} {
		s := New(makeEntries(1), Random, wrap, rand.New(rand.NewSource(7)))
		checkInvariants(t, s, 1)
		one := s.entries[0]
		if e, ok := s.Next(); ok || !sameEntry(e, one) {
			t.Fatalf("n=1 random Next = %+v,%v", e, ok)
		}
		if e, ok := s.Prev(); ok || !sameEntry(e, one) {
			t.Fatalf("n=1 random Prev = %+v,%v", e, ok)
		}
		if e, ok := s.First(); !ok || !sameEntry(e, one) {
			t.Fatalf("n=1 random First = %+v,%v", e, ok)
		}
		if e, ok := s.Last(); !ok || !sameEntry(e, one) {
			t.Fatalf("n=1 random Last = %+v,%v", e, ok)
		}
	}

	// nil rng is time-seeded and must work.
	s := New(entries, Random, true, nil)
	checkInvariants(t, s, len(entries))
	order := consumeRandomCycle(t, s, len(entries))
	if len(order) != len(entries) {
		t.Fatalf("cycle order length = %d", len(order))
	}
	last := s.Index()
	next, ok := s.Next()
	if !ok || s.Index() == last || !sameEntry(next, entries[s.Index()]) {
		t.Fatalf("cycle transition after nil rng failed: next=%+v ok=%v idx=%d last=%d", next, ok, s.Index(), last)
	}

	// All entries should be reachable as the initial random entry.
	counts := make(map[int]int)
	for seed := 0; seed < 300; seed++ {
		s := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
		counts[s.Index()]++
		checkInvariants(t, s, len(entries))
	}
	for i := 0; i < len(entries); i++ {
		if counts[i] == 0 {
			t.Errorf("index %d never selected as initial entry", i)
		}
	}
}

func TestRandomCyclesProperty(t *testing.T) {
	for seed := 0; seed < 1000; seed++ {
		rng := rand.New(rand.NewSource(int64(seed)))
		n := 2 + seed%6
		entries := makeEntries(n)
		s := New(entries, Random, true, rng)
		if s.Mode() != Random || !s.Wrap() || s.Len() != n {
			t.Fatalf("seed %d: unexpected initial state", seed)
		}
		checkInvariants(t, s, n)

		prevLast := -1
		const cycles = 4
		for c := 0; c < cycles; c++ {
			seen := make([]bool, n)
			var first, last int
			if c == 0 {
				first = s.Index()
				cur, ok := s.Current()
				if !ok || !sameEntry(cur, entries[first]) {
					t.Fatalf("seed %d: bad initial current", seed)
				}
			} else {
				e, ok := s.Next()
				if !ok {
					t.Fatalf("seed %d cycle %d: Next to new cycle failed", seed, c)
				}
				first = s.Index()
				if !sameEntry(e, entries[first]) {
					t.Fatalf("seed %d cycle %d: Next entry mismatch", seed, c)
				}
				if first == prevLast {
					t.Fatalf("seed %d cycle %d: immediate repeat %d across cycle boundary", seed, c, first)
				}
			}
			if seen[first] {
				t.Fatalf("seed %d cycle %d: duplicate first %d", seed, c, first)
			}
			seen[first] = true
			last = first

			for i := 1; i < n; i++ {
				e, ok := s.Next()
				if !ok {
					t.Fatalf("seed %d cycle %d step %d: Next failed", seed, c, i)
				}
				idx := s.Index()
				if !sameEntry(e, entries[idx]) {
					t.Fatalf("seed %d cycle %d step %d: Next entry mismatch", seed, c, i)
				}
				if seen[idx] {
					t.Fatalf("seed %d cycle %d: duplicate index %d", seed, c, idx)
				}
				seen[idx] = true
				last = idx
			}
			for i, v := range seen {
				if !v {
					t.Fatalf("seed %d cycle %d: missing index %d", seed, c, i)
				}
			}
			if len(s.bag) != 0 {
				t.Fatalf("seed %d cycle %d: bag not empty at cycle end: %v", seed, c, s.bag)
			}
			prevLast = last
			checkInvariants(t, s, n)
		}
	}
}

func TestRandomWrapOff(t *testing.T) {
	for seed := 0; seed < 50; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		s := New(entries, Random, false, rand.New(rand.NewSource(int64(seed))))
		checkInvariants(t, s, n)

		order := make([]int, 0, n)
		order = append(order, s.Index())
		for i := 1; i < n; i++ {
			if _, ok := s.Next(); !ok {
				t.Fatalf("seed %d: Next failed mid-cycle at %d", seed, i)
			}
			order = append(order, s.Index())
		}
		lastIdx := s.Index()
		lastEntry, _ := s.Current()

		// End of finished cycle with wrap off stays put and returns false.
		if e, ok := s.Next(); ok || s.Index() != lastIdx || !sameEntry(e, lastEntry) {
			t.Fatalf("seed %d: Next at finished cycle = %+v,%v idx=%d; want stay at %d", seed, e, ok, s.Index(), lastIdx)
		}
		if e, ok := s.Next(); ok || s.Index() != lastIdx || !sameEntry(e, lastEntry) {
			t.Fatalf("seed %d: repeated Next at boundary should stay put", seed)
		}

		// Prev still walks back through existing history with wrap off.
		for i := n - 2; i >= 0; i-- {
			e, ok := s.Prev()
			if !ok || s.Index() != order[i] || !sameEntry(e, entries[order[i]]) {
				t.Fatalf("seed %d: Prev back to %d = %+v,%v idx=%d", seed, i, e, ok, s.Index())
			}
		}
		start := order[0]
		startEntry, _ := s.Current()
		if e, ok := s.Prev(); ok || s.Index() != start || !sameEntry(e, startEntry) {
			t.Fatalf("seed %d: Prev at history start with wrap off = %+v,%v idx=%d; want stay at %d", seed, e, ok, s.Index(), start)
		}

		// Next replays forward history back to the tip.
		for i := 1; i < n; i++ {
			e, ok := s.Next()
			if !ok || s.Index() != order[i] || !sameEntry(e, entries[order[i]]) {
				t.Fatalf("seed %d: Next replay step %d = %+v,%v idx=%d", seed, i, e, ok, s.Index())
			}
		}
		if e, ok := s.Next(); ok || s.Index() != lastIdx || !sameEntry(e, lastEntry) {
			t.Fatalf("seed %d: Next at end after replay should fail", seed)
		}

		// Enabling wrap lets Next start a fresh cycle without repeating.
		s.SetWrap(true)
		e, ok := s.Next()
		if !ok || s.Index() == lastIdx || !sameEntry(e, entries[s.Index()]) {
			t.Fatalf("seed %d: Next after enabling wrap failed: %+v,%v idx=%d", seed, e, ok, s.Index())
		}
		checkInvariants(t, s, n)
	}
}

func TestRandomPrevAtHistoryStart(t *testing.T) {
	for seed := 0; seed < 50; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		s := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
		checkInvariants(t, s, n)

		seen := map[int]bool{s.Index(): true}

		// Pull all remaining items from the bag one by one from its tail.
		for pull := 0; pull < n-1; pull++ {
			oldCur, oldOK := s.Current()
			oldIdx := s.Index()
			if !oldOK {
				t.Fatalf("seed %d: missing current", seed)
			}
			p, ok := s.Prev()
			if !ok {
				t.Fatalf("seed %d pull %d: Prev at start with wrap on failed", seed, pull)
			}
			newIdx := s.Index()
			if newIdx == oldIdx {
				t.Fatalf("seed %d pull %d: Prev repeated index %d", seed, pull, newIdx)
			}
			if !sameEntry(p, entries[newIdx]) {
				t.Fatalf("seed %d pull %d: Prev entry mismatch", seed, pull)
			}
			if seen[newIdx] {
				t.Fatalf("seed %d pull %d: pulled duplicate index %d", seed, pull, newIdx)
			}
			seen[newIdx] = true

			// Next returns to where we were; Prev returns to the pulled item.
			nxt, nxtOK := s.Next()
			if !nxtOK || s.Index() != oldIdx || !sameEntry(nxt, oldCur) {
				t.Fatalf("seed %d pull %d: Next after backward wrap = %+v,%v idx=%d; want %+v idx %d",
					seed, pull, nxt, nxtOK, s.Index(), oldCur, oldIdx)
			}
			back, backOK := s.Prev()
			if !backOK || s.Index() != newIdx || !sameEntry(back, p) {
				t.Fatalf("seed %d pull %d: Prev back = %+v,%v idx=%d; want %+v idx %d",
					seed, pull, back, backOK, s.Index(), p, newIdx)
			}
			checkInvariants(t, s, n)
		}

		for i := 0; i < n; i++ {
			if !seen[i] {
				t.Fatalf("seed %d: backward pulls missed index %d", seed, i)
			}
		}
		if len(s.bag) != 0 {
			t.Fatalf("seed %d: bag should be empty after pulling all items, got %v", seed, s.bag)
		}

		// With the bag empty, Prev refills and avoids repeating the current.
		oldCur, _ := s.Current()
		oldIdx := s.Index()
		p, ok := s.Prev()
		if !ok || s.Index() == oldIdx || !sameEntry(p, entries[s.Index()]) {
			t.Fatalf("seed %d: Prev wrap with empty bag = %+v,%v idx=%d; old idx %d", seed, p, ok, s.Index(), oldIdx)
		}
		nxt, ok := s.Next()
		if !ok || !sameEntry(nxt, oldCur) || s.Index() != oldIdx {
			t.Fatalf("seed %d: Next after refill wrap = %+v,%v idx=%d; want %+v idx %d", seed, nxt, ok, s.Index(), oldCur, oldIdx)
		}
		checkInvariants(t, s, n)
	}

	t.Run("wrap off at start", func(t *testing.T) {
		for seed := 0; seed < 20; seed++ {
			n := 3 + seed%3
			entries := makeEntries(n)
			s := New(entries, Random, false, rand.New(rand.NewSource(int64(seed))))
			startCur, _ := s.Current()
			startIdx := s.Index()
			if e, ok := s.Prev(); ok || s.Index() != startIdx || !sameEntry(e, startCur) {
				t.Fatalf("seed %d: Prev at start with wrap off = %+v,%v idx=%d", seed, e, ok, s.Index())
			}
			if _, ok := s.Next(); !ok {
				t.Fatalf("seed %d: Next failed", seed)
			}
			if _, ok := s.Prev(); !ok {
				t.Fatalf("seed %d: Prev back failed", seed)
			}
			if e, ok := s.Prev(); ok || s.Index() != startIdx || !sameEntry(e, startCur) {
				t.Fatalf("seed %d: Prev at start after returning = %+v,%v idx=%d", seed, e, ok, s.Index())
			}
		}
	})
}

func TestNextPrevConsistencyProperty(t *testing.T) {
	for seed := 0; seed < 1000; seed++ {
		n := 2 + seed%6
		entries := makeEntries(n)
		rng := rand.New(rand.NewSource(int64(seed)*31 + 5))
		ops := rand.New(rand.NewSource(int64(seed)*17 + 9))
		mode := Ordered
		if seed%2 == 1 {
			mode = Random
		}
		wrap := seed%3 != 0
		s := New(entries, mode, wrap, rng)
		checkInvariants(t, s, n)

		for step := 0; step < 60; step++ {
			switch ops.Intn(10) {
			case 0: // Next, then verify inverse and replay.
				oldCur, oldOK := s.Current()
				oldIdx := s.Index()
				next, ok := s.Next()
				if ok {
					if !oldOK {
						t.Fatalf("seed %d step %d: Next ok on empty", seed, step)
					}
					newIdx := s.Index()
					if newIdx == oldIdx {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Next did not move (idx %d)", seed, step, s.Mode(), s.Wrap(), oldIdx)
					}
					if !sameEntry(next, entries[newIdx]) {
						t.Fatalf("seed %d step %d: Next entry mismatch", seed, step)
					}
					if cur, curOK := s.Current(); !curOK || !sameEntry(cur, next) {
						t.Fatalf("seed %d step %d: Current does not match Next result", seed, step)
					}
					back, backOK := s.Prev()
					if !backOK || s.Index() != oldIdx || !sameEntry(back, oldCur) {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Prev after Next = %+v,%v idx=%d; want old %+v idx %d",
							seed, step, s.Mode(), s.Wrap(), back, backOK, s.Index(), oldCur, oldIdx)
					}
					again, againOK := s.Next()
					if !againOK || s.Index() != newIdx || !sameEntry(again, next) {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Next replay after Prev = %+v,%v idx=%d; want %+v idx %d",
							seed, step, s.Mode(), s.Wrap(), again, againOK, s.Index(), next, newIdx)
					}
					backAgain, backAgainOK := s.Prev()
					if !backAgainOK || s.Index() != oldIdx || !sameEntry(backAgain, oldCur) {
						t.Fatalf("seed %d step %d: second Prev after Next failed", seed, step)
					}
				} else {
					cur, curOK := s.Current()
					if curOK != oldOK || s.Index() != oldIdx || (oldOK && !sameEntry(cur, oldCur)) {
						t.Fatalf("seed %d step %d: Next false changed state", seed, step)
					}
				}

			case 1: // Prev, then verify inverse and replay.
				oldCur, oldOK := s.Current()
				oldIdx := s.Index()
				prev, ok := s.Prev()
				if ok {
					if !oldOK {
						t.Fatalf("seed %d step %d: Prev ok on empty", seed, step)
					}
					newIdx := s.Index()
					if newIdx == oldIdx {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Prev did not move (idx %d)", seed, step, s.Mode(), s.Wrap(), oldIdx)
					}
					if !sameEntry(prev, entries[newIdx]) {
						t.Fatalf("seed %d step %d: Prev entry mismatch", seed, step)
					}
					if cur, curOK := s.Current(); !curOK || !sameEntry(cur, prev) {
						t.Fatalf("seed %d step %d: Current does not match Prev result", seed, step)
					}
					fwd, fwdOK := s.Next()
					if !fwdOK || s.Index() != oldIdx || !sameEntry(fwd, oldCur) {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Next after Prev = %+v,%v idx=%d; want old %+v idx %d",
							seed, step, s.Mode(), s.Wrap(), fwd, fwdOK, s.Index(), oldCur, oldIdx)
					}
					again, againOK := s.Prev()
					if !againOK || s.Index() != newIdx || !sameEntry(again, prev) {
						t.Fatalf("seed %d step %d mode=%v wrap=%v: Prev after Next = %+v,%v idx=%d; want %+v idx %d",
							seed, step, s.Mode(), s.Wrap(), again, againOK, s.Index(), prev, newIdx)
					}
					fwdAgain, fwdAgainOK := s.Next()
					if !fwdAgainOK || s.Index() != oldIdx || !sameEntry(fwdAgain, oldCur) {
						t.Fatalf("seed %d step %d: second Next after Prev failed", seed, step)
					}
				} else {
					cur, curOK := s.Current()
					if curOK != oldOK || s.Index() != oldIdx || (oldOK && !sameEntry(cur, oldCur)) {
						t.Fatalf("seed %d step %d: Prev false changed state", seed, step)
					}
				}

			case 2:
				e, ok := s.First()
				if !ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
					t.Fatalf("seed %d step %d: First = %+v,%v idx=%d", seed, step, e, ok, s.Index())
				}
			case 3:
				e, ok := s.Last()
				if !ok || s.Index() != n-1 || !sameEntry(e, entries[n-1]) {
					t.Fatalf("seed %d step %d: Last = %+v,%v idx=%d", seed, step, e, ok, s.Index())
				}
			case 4:
				target := ops.Intn(n)
				if !s.SelectPath(entries[target].Path) || s.Index() != target {
					t.Fatalf("seed %d step %d: SelectPath(%q) failed idx=%d", seed, step, entries[target].Path, s.Index())
				}
				if cur, ok := s.Current(); !ok || !sameEntry(cur, entries[target]) {
					t.Fatalf("seed %d step %d: SelectPath current mismatch", seed, step)
				}
			case 5:
				oldCur, oldOK := s.Current()
				newMode := Ordered
				if s.Mode() == Ordered {
					newMode = Random
				}
				got, ok := s.SetMode(newMode)
				if !ok || !oldOK || !sameEntry(got, oldCur) || s.Mode() != newMode {
					t.Fatalf("seed %d step %d: SetMode(%v) = %+v,%v mode=%v; want old %+v",
						seed, step, newMode, got, ok, s.Mode(), oldCur)
				}
				if cur, curOK := s.Current(); !curOK || !sameEntry(cur, oldCur) {
					t.Fatalf("seed %d step %d: SetMode changed current", seed, step)
				}
			case 6:
				oldCur, _ := s.Current()
				got, ok := s.SetMode(s.Mode())
				if !ok || !sameEntry(got, oldCur) {
					t.Fatalf("seed %d step %d: same-mode SetMode = %+v,%v", seed, step, got, ok)
				}
			case 7:
				oldCur, _ := s.Current()
				s.SetWrap(!s.Wrap())
				if cur, ok := s.Current(); !ok || !sameEntry(cur, oldCur) {
					t.Fatalf("seed %d step %d: SetWrap changed current", seed, step)
				}
			case 8:
				target := ops.Intn(n)
				messy := filepath.Join(filepath.Dir(entries[target].Path), ".", filepath.Base(entries[target].Path))
				if !s.SelectPath(messy) || s.Index() != target {
					t.Fatalf("seed %d step %d: SelectPath messy %q failed idx=%d", seed, step, messy, s.Index())
				}
			case 9:
				s.Next()
			}
			checkInvariants(t, s, n)
		}
	}
}

func TestFirstLastSelectPathBothModes(t *testing.T) {
	for seed := 0; seed < 100; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		s := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
		s.Next()
		s.Next()

		// First resets the random cycle around index 0.
		e, ok := s.First()
		if !ok || !sameEntry(e, entries[0]) {
			t.Fatalf("seed %d: First = %+v,%v", seed, e, ok)
		}
		checkFreshCycleStart(t, s, 0)
		consumeRandomCycle(t, s, n)

		// Last resets the random cycle around index n-1.
		e, ok = s.Last()
		if !ok || !sameEntry(e, entries[n-1]) {
			t.Fatalf("seed %d: Last = %+v,%v", seed, e, ok)
		}
		checkFreshCycleStart(t, s, n-1)
		consumeRandomCycle(t, s, n)

		// SelectPath resets the random cycle around the selected index.
		target := (seed * 3) % n
		messy := filepath.Join(filepath.Dir(entries[target].Path), ".", filepath.Base(entries[target].Path))
		if !s.SelectPath(messy) {
			t.Fatalf("seed %d: SelectPath(%q) failed", seed, messy)
		}
		checkFreshCycleStart(t, s, target)
		// Selecting the same path again still resets a fresh cycle.
		if !s.SelectPath(entries[target].Path) {
			t.Fatalf("seed %d: repeated SelectPath failed", seed)
		}
		checkFreshCycleStart(t, s, target)
		consumeRandomCycle(t, s, n)

		// Missing path fails and leaves state untouched.
		before, _ := s.Current()
		beforeIdx := s.Index()
		if s.SelectPath("/pics/does-not-exist.jpg") {
			t.Fatalf("seed %d: SelectPath missing returned true", seed)
		}
		if after, ok := s.Current(); !ok || !sameEntry(after, before) || s.Index() != beforeIdx {
			t.Fatalf("seed %d: SelectPath missing changed current", seed)
		}
		checkInvariants(t, s, n)
	}

	t.Run("ordered", func(t *testing.T) {
		entries := makeEntries(5)
		s := New(entries, Ordered, false, rand.New(rand.NewSource(1)))
		s.Next()
		s.Next()
		if e, ok := s.First(); !ok || s.Index() != 0 || !sameEntry(e, entries[0]) {
			t.Fatalf("First = %+v,%v idx=%d", e, ok, s.Index())
		}
		if e, ok := s.Last(); !ok || s.Index() != 4 || !sameEntry(e, entries[4]) {
			t.Fatalf("Last = %+v,%v idx=%d", e, ok, s.Index())
		}
		messy := filepath.Join(filepath.Dir(entries[2].Path), ".", filepath.Base(entries[2].Path))
		if !s.SelectPath(messy) || s.Index() != 2 {
			t.Fatalf("SelectPath messy failed idx=%d", s.Index())
		}
		if s.SelectPath("/pics/missing.jpg") || s.Index() != 2 {
			t.Fatalf("SelectPath missing should fail and keep idx 2")
		}
		if s.Mode() != Ordered {
			t.Fatalf("mode changed to %v", s.Mode())
		}
		checkInvariants(t, s, 5)
	})

	t.Run("relative entries path matching", func(t *testing.T) {
		entries := []scan.Entry{
			{Path: "album/img1.jpg", Name: "img1.jpg"},
			{Path: "album/img2.jpg", Name: "img2.jpg"},
		}
		s := New(entries, Ordered, false, rand.New(rand.NewSource(1)))
		if !s.SelectPath("./album/./img2.jpg") || s.Index() != 1 {
			t.Fatalf("SelectPath relative variant failed idx=%d", s.Index())
		}
		if !s.SelectPath("album/img1.jpg") || s.Index() != 0 {
			t.Fatalf("SelectPath exact relative failed idx=%d", s.Index())
		}
	})
}

func TestSetModeAndWrap(t *testing.T) {
	for seed := 0; seed < 100; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		s := New(entries, Ordered, seed%2 == 0, rand.New(rand.NewSource(int64(seed))))
		k := seed % n
		if !s.SelectPath(entries[k].Path) {
			t.Fatalf("seed %d: SelectPath failed", seed)
		}
		cur, _ := s.Current()

		// Ordered -> Random keeps current as first item of a fresh cycle.
		got, ok := s.SetMode(Random)
		if !ok || !sameEntry(got, cur) || s.Mode() != Random || s.Index() != k {
			t.Fatalf("seed %d: Ordered->Random = %+v,%v mode=%v idx=%d; want idx %d", seed, got, ok, s.Mode(), s.Index(), k)
		}
		checkFreshCycleStart(t, s, k)

		// Same mode is a no-op.
		histLen := len(s.history)
		bagLen := len(s.bag)
		got, ok = s.SetMode(Random)
		if !ok || !sameEntry(got, cur) || len(s.history) != histLen || len(s.bag) != bagLen || s.Index() != k {
			t.Fatalf("seed %d: same-mode SetMode changed state", seed)
		}

		// Advance, then switch back Random -> Ordered keeping current index.
		if _, ok := s.Next(); !ok {
			t.Fatalf("seed %d: Next failed", seed)
		}
		cur2, _ := s.Current()
		idx2 := s.Index()
		got, ok = s.SetMode(Ordered)
		if !ok || !sameEntry(got, cur2) || s.Mode() != Ordered || s.Index() != idx2 {
			t.Fatalf("seed %d: Random->Ordered = %+v,%v idx=%d; want %+v idx %d", seed, got, ok, s.Index(), cur2, idx2)
		}
		if cur3, ok := s.Current(); !ok || !sameEntry(cur3, cur2) {
			t.Fatalf("seed %d: current changed after Random->Ordered", seed)
		}
		// Same ordered mode no-op.
		got, ok = s.SetMode(Ordered)
		if !ok || !sameEntry(got, cur2) || s.Index() != idx2 {
			t.Fatalf("seed %d: same-mode Ordered SetMode failed", seed)
		}
		checkInvariants(t, s, n)
	}

	t.Run("single entry", func(t *testing.T) {
		one := makeEntries(1)
		s := New(one, Ordered, true, rand.New(rand.NewSource(3)))
		if e, ok := s.SetMode(Random); !ok || !sameEntry(e, one[0]) || s.Mode() != Random {
			t.Fatalf("n=1 Ordered->Random = %+v,%v mode=%v", e, ok, s.Mode())
		}
		checkFreshCycleStart(t, s, 0)
		if e, ok := s.Next(); ok || !sameEntry(e, one[0]) {
			t.Fatalf("n=1 random Next = %+v,%v", e, ok)
		}
		if e, ok := s.SetMode(Ordered); !ok || !sameEntry(e, one[0]) || s.Mode() != Ordered {
			t.Fatalf("n=1 Random->Ordered = %+v,%v mode=%v", e, ok, s.Mode())
		}
	})

	t.Run("toggle wrap at cycle boundary", func(t *testing.T) {
		n := 4
		entries := makeEntries(n)
		s := New(entries, Random, false, rand.New(rand.NewSource(9)))
		consumeRandomCycle(t, s, n)
		lastIdx := s.Index()
		lastEntry, _ := s.Current()
		if e, ok := s.Next(); ok || s.Index() != lastIdx || !sameEntry(e, lastEntry) {
			t.Fatalf("Next at finished cycle with wrap off = %+v,%v idx=%d", e, ok, s.Index())
		}
		s.SetWrap(true)
		if !s.Wrap() {
			t.Fatal("SetWrap(true) did not take effect")
		}
		next, ok := s.Next()
		if !ok || s.Index() == lastIdx || !sameEntry(next, entries[s.Index()]) {
			t.Fatalf("Next after enabling wrap = %+v,%v idx=%d last=%d", next, ok, s.Index(), lastIdx)
		}
		checkInvariants(t, s, n)

		// Disable wrap just before a cycle finishes: the last draw succeeds,
		// then Next stops.
		s2 := New(entries, Random, false, rand.New(rand.NewSource(11)))
		for i := 1; i < n-1; i++ {
			if _, ok := s2.Next(); !ok {
				t.Fatalf("Next failed at step %d", i)
			}
		}
		s2.SetWrap(true)
		if e, ok := s2.Next(); !ok {
			t.Fatalf("last draw of cycle failed: %+v", e)
		}
		finishedIdx := s2.Index()
		finishedEntry, _ := s2.Current()
		s2.SetWrap(false)
		if e, ok := s2.Next(); ok || s2.Index() != finishedIdx || !sameEntry(e, finishedEntry) {
			t.Fatalf("Next at boundary with wrap disabled = %+v,%v idx=%d", e, ok, s2.Index())
		}
		checkInvariants(t, s2, n)
	})
}

func TestUpdate(t *testing.T) {
	t.Run("ordered keeps path and reindexes", func(t *testing.T) {
		entries := makeEntries(4)
		s := New(entries, Ordered, false, rand.New(rand.NewSource(1)))
		if !s.SelectPath(entries[2].Path) {
			t.Fatal("SelectPath failed")
		}
		newX := scan.Entry{Path: "/pics/new.jpg", Name: "new.jpg"}
		newEntries := append([]scan.Entry{newX}, entries...)
		got, ok := s.Update(newEntries)
		if !ok || s.Len() != 5 || s.Index() != 3 || !sameEntry(got, entries[2]) {
			t.Fatalf("Update = %+v,%v len=%d idx=%d; want entries[2] idx 3", got, ok, s.Len(), s.Index())
		}
		if cur, ok := s.Current(); !ok || !sameEntry(cur, entries[2]) {
			t.Fatalf("Current after Update = %+v,%v", cur, ok)
		}
		checkInvariants(t, s, 5)
	})

	t.Run("ordered vanished clamps", func(t *testing.T) {
		entries := makeEntries(4)
		s := New(entries, Ordered, false, rand.New(rand.NewSource(1)))
		s.SelectPath(entries[2].Path) // index 2

		// Current (index 2) removed; new length 3 keeps index 2 -> entries[3].
		removedCur := []scan.Entry{entries[0], entries[1], entries[3]}
		got, ok := s.Update(removedCur)
		if !ok || s.Index() != 2 || !sameEntry(got, entries[3]) {
			t.Fatalf("Update after removing current = %+v,%v idx=%d; want entries[3] idx 2", got, ok, s.Index())
		}
		checkInvariants(t, s, 3)

		// Old index 2 clamped to length 2 -> index 1.
		shrunk := []scan.Entry{entries[0], entries[1]}
		got, ok = s.Update(shrunk)
		if !ok || s.Index() != 1 || !sameEntry(got, entries[1]) {
			t.Fatalf("Update clamped = %+v,%v idx=%d; want entries[1] idx 1", got, ok, s.Index())
		}

		// Empty snapshot clears everything.
		got, ok = s.Update(nil)
		if ok || got != (scan.Entry{}) || s.Len() != 0 || s.Index() != -1 {
			t.Fatalf("Update empty = %+v,%v len=%d idx=%d", got, ok, s.Len(), s.Index())
		}
		if _, ok := s.Current(); ok {
			t.Fatal("Current ok after empty Update")
		}
		if _, ok := s.Next(); ok {
			t.Fatal("Next ok after empty Update")
		}
		if _, ok := s.Prev(); ok {
			t.Fatal("Prev ok after empty Update")
		}
		if _, ok := s.First(); ok {
			t.Fatal("First ok after empty Update")
		}
		if _, ok := s.Last(); ok {
			t.Fatal("Last ok after empty Update")
		}
		if s.SelectPath(entries[0].Path) {
			t.Fatal("SelectPath ok after empty Update")
		}
		if s.Mode() != Ordered || s.Wrap() != false {
			t.Fatalf("Update changed mode/wrap: %v/%v", s.Mode(), s.Wrap())
		}
	})

	t.Run("ordered old empty becomes nonempty", func(t *testing.T) {
		entries := makeEntries(3)
		s := New(nil, Ordered, true, rand.New(rand.NewSource(1)))
		got, ok := s.Update(entries)
		if !ok || s.Index() != 0 || !sameEntry(got, entries[0]) {
			t.Fatalf("Update from empty = %+v,%v idx=%d", got, ok, s.Index())
		}
		checkInvariants(t, s, 3)
	})

	t.Run("random keeps path resets cycle", func(t *testing.T) {
		seed := int64(17)
		entries := makeEntries(4)
		s := New(entries, Random, true, rand.New(rand.NewSource(seed)))
		s.SelectPath(entries[1].Path)
		s.Next()
		s.Next()
		cur, _ := s.Current()
		reordered := []scan.Entry{entries[0], entries[3], entries[1], entries[2]}
		wantIdx := -1
		for i, e := range reordered {
			if e.Path == cur.Path {
				wantIdx = i
				break
			}
		}
		got, ok := s.Update(reordered)
		if !ok || !sameEntry(got, cur) || s.Index() != wantIdx {
			t.Fatalf("Update random keeps path = %+v,%v idx=%d; want %+v idx %d", got, ok, s.Index(), cur, wantIdx)
		}
		checkFreshCycleStart(t, s, wantIdx)
		consumeRandomCycle(t, s, 4)

		// Reindex a known current path.
		s.SelectPath(entries[1].Path)
		got, ok = s.Update(reordered) // entries[1] now at index 2
		if !ok || !sameEntry(got, entries[1]) || s.Index() != 2 {
			t.Fatalf("Update random reindex = %+v,%v idx=%d; want entries[1] idx 2", got, ok, s.Index())
		}
		checkFreshCycleStart(t, s, 2)
		consumeRandomCycle(t, s, 4)
	})

	t.Run("random vanished picks fresh random cycle", func(t *testing.T) {
		for seed := 0; seed < 100; seed++ {
			entries := makeEntries(4)
			s := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
			if _, ok := s.Next(); !ok {
				t.Fatalf("seed %d: Next failed", seed)
			}
			cur, _ := s.Current()
			var remaining []scan.Entry
			for _, e := range entries {
				if e.Path != cur.Path {
					remaining = append(remaining, e)
				}
			}
			got, ok := s.Update(remaining)
			if !ok || s.Len() != 3 || sameEntry(got, cur) {
				t.Fatalf("seed %d: Update vanished = %+v,%v len=%d", seed, got, ok, s.Len())
			}
			if !sameEntry(got, remaining[s.Index()]) {
				t.Fatalf("seed %d: current not in new snapshot", seed)
			}
			checkFreshCycleStart(t, s, s.Index())
			consumeRandomCycle(t, s, 3)
		}
	})

	t.Run("random same snapshot resets cycle around current", func(t *testing.T) {
		entries := makeEntries(5)
		s := New(entries, Random, true, rand.New(rand.NewSource(21)))
		s.Next()
		s.Next()
		cur, _ := s.Current()
		idx := s.Index()
		got, ok := s.Update(entries)
		if !ok || !sameEntry(got, cur) || s.Index() != idx {
			t.Fatalf("Update same snapshot = %+v,%v idx=%d; want %+v idx %d", got, ok, s.Index(), cur, idx)
		}
		checkFreshCycleStart(t, s, idx)
		consumeRandomCycle(t, s, 5)
	})

	t.Run("empty preserves mode and recovers", func(t *testing.T) {
		for _, mode := range []Mode{Ordered, Random} {
			entries := makeEntries(3)
			s := New(entries, mode, true, rand.New(rand.NewSource(5)))
			s.Next()
			got, ok := s.Update([]scan.Entry{})
			if ok || got != (scan.Entry{}) || s.Len() != 0 || s.Mode() != mode || !s.Wrap() {
				t.Fatalf("mode %v: Update empty = %+v,%v len=%d mode=%v wrap=%v", mode, got, ok, s.Len(), s.Mode(), s.Wrap())
			}
			if e, ok := s.SetMode(Ordered); ok || e != (scan.Entry{}) {
				t.Fatalf("mode %v: SetMode on empty after Update = %+v,%v", mode, e, ok)
			}
			got, ok = s.Update(entries)
			if !ok || s.Len() != 3 || s.Mode() != mode || !s.Wrap() {
				t.Fatalf("mode %v: recovery Update = %+v,%v len=%d mode=%v", mode, got, ok, s.Len(), s.Mode())
			}
			if mode == Ordered {
				if s.Index() != 0 || !sameEntry(got, entries[0]) {
					t.Fatalf("ordered recovery idx=%d entry=%+v", s.Index(), got)
				}
			} else {
				checkFreshCycleStart(t, s, s.Index())
				consumeRandomCycle(t, s, 3)
			}
			checkInvariants(t, s, 3)
		}
	})
}

func TestDefensiveCopy(t *testing.T) {
	entries := makeEntries(3)
	originalPath := entries[0].Path
	s := New(entries, Ordered, true, rand.New(rand.NewSource(1)))
	entries[0].Path = "/mutated/img00.jpg"
	if cur, ok := s.Current(); !ok || cur.Path != originalPath {
		t.Fatalf("New aliases input slice: Current = %+v,%v; want path %q", cur, ok, originalPath)
	}

	newEntries := makeEntries(2)
	if _, ok := s.Update(newEntries); !ok {
		t.Fatal("Update failed")
	}
	wantPath := newEntries[0].Path
	newEntries[0].Path = "/mutated/new.jpg"
	if cur, ok := s.Current(); !ok || cur.Path != wantPath {
		t.Fatalf("Update aliases input slice: Current = %+v,%v; want path %q", cur, ok, wantPath)
	}

	// Random mode also keeps its own copy.
	entries2 := makeEntries(3)
	r := New(entries2, Random, false, rand.New(rand.NewSource(2)))
	origPaths := make(map[string]bool)
	for _, e := range entries2 {
		origPaths[e.Path] = true
	}
	for i := range entries2 {
		entries2[i].Path = fmt.Sprintf("/mutated/r%d.jpg", i)
	}
	for i := 0; i < 3; i++ {
		if i > 0 {
			if _, ok := r.Next(); !ok {
				t.Fatalf("Next failed at %d", i)
			}
		}
		cur, _ := r.Current()
		if !origPaths[cur.Path] {
			t.Fatalf("Random New aliases input slice: current path %q", cur.Path)
		}
	}
}

func TestRandomDeterministicWithSameSeed(t *testing.T) {
	for seed := 0; seed < 30; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		s1 := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
		s2 := New(entries, Random, true, rand.New(rand.NewSource(int64(seed))))
		if s1.Index() != s2.Index() {
			t.Fatalf("seed %d: initial index differs: %d vs %d", seed, s1.Index(), s2.Index())
		}
		for i := 0; i < 100; i++ {
			switch i % 5 {
			case 0, 1:
				e1, ok1 := s1.Next()
				e2, ok2 := s2.Next()
				if ok1 != ok2 || !sameEntry(e1, e2) || s1.Index() != s2.Index() {
					t.Fatalf("seed %d step %d: Next differs between identical seeds", seed, i)
				}
			case 2:
				e1, ok1 := s1.Prev()
				e2, ok2 := s2.Prev()
				if ok1 != ok2 || !sameEntry(e1, e2) || s1.Index() != s2.Index() {
					t.Fatalf("seed %d step %d: Prev differs between identical seeds", seed, i)
				}
			case 3:
				s1.SetWrap(!s1.Wrap())
				s2.SetWrap(!s2.Wrap())
			case 4:
				s1.First()
				s2.First()
			}
			if s1.Index() != s2.Index() {
				t.Fatalf("seed %d step %d: indices diverged", seed, i)
			}
		}
	}
}

func TestRandomOpsWithUpdateProperty(t *testing.T) {
	for seed := 0; seed < 1000; seed++ {
		entries := makeEntries(seed % 5)
		shadow := cloneEntries(entries)
		rng := rand.New(rand.NewSource(int64(seed) + 1000))
		ops := rand.New(rand.NewSource(int64(seed)*101 + 7))
		mode := Ordered
		if seed%2 == 1 {
			mode = Random
		}
		wrap := seed%3 != 0
		s := New(entries, mode, wrap, rng)
		checkInvariants(t, s, len(shadow))
		counter := 0

		for step := 0; step < 60; step++ {
			oldCur, oldOK := s.Current()
			oldIdx := s.Index()
			oldMode := s.Mode()
			oldWrap := s.Wrap()

			switch ops.Intn(8) {
			case 0: // Next
				cur, ok := s.Next()
				curNow, curNowOK := s.Current()
				if ok {
					if len(shadow) == 0 {
						t.Fatalf("seed %d step %d: Next ok on empty", seed, step)
					}
					if !curNowOK || !sameEntry(cur, curNow) || !sameEntry(cur, shadow[s.Index()]) {
						t.Fatalf("seed %d step %d: Next result/current mismatch", seed, step)
					}
					if len(shadow) > 1 && s.Index() == oldIdx {
						t.Fatalf("seed %d step %d: Next did not move (n=%d, idx=%d)", seed, step, len(shadow), oldIdx)
					}
				} else {
					if len(shadow) == 0 {
						if cur != (scan.Entry{}) {
							t.Fatalf("seed %d step %d: empty Next returned %+v", seed, step, cur)
						}
					} else if !sameEntry(cur, oldCur) || !sameEntry(curNow, oldCur) || s.Index() != oldIdx {
						t.Fatalf("seed %d step %d: Next false changed state", seed, step)
					}
				}

			case 1: // Prev
				cur, ok := s.Prev()
				curNow, curNowOK := s.Current()
				if ok {
					if len(shadow) == 0 {
						t.Fatalf("seed %d step %d: Prev ok on empty", seed, step)
					}
					if !curNowOK || !sameEntry(cur, curNow) || !sameEntry(cur, shadow[s.Index()]) {
						t.Fatalf("seed %d step %d: Prev result/current mismatch", seed, step)
					}
					if len(shadow) > 1 && s.Index() == oldIdx {
						t.Fatalf("seed %d step %d: Prev did not move (n=%d, idx=%d)", seed, step, len(shadow), oldIdx)
					}
				} else {
					if len(shadow) == 0 {
						if cur != (scan.Entry{}) {
							t.Fatalf("seed %d step %d: empty Prev returned %+v", seed, step, cur)
						}
					} else if !sameEntry(cur, oldCur) || !sameEntry(curNow, oldCur) || s.Index() != oldIdx {
						t.Fatalf("seed %d step %d: Prev false changed state", seed, step)
					}
				}

			case 2: // First or Last
				if ops.Intn(2) == 0 {
					cur, ok := s.First()
					if len(shadow) == 0 {
						if ok || cur != (scan.Entry{}) {
							t.Fatalf("seed %d step %d: empty First = %+v,%v", seed, step, cur, ok)
						}
					} else if !ok || s.Index() != 0 || !sameEntry(cur, shadow[0]) {
						t.Fatalf("seed %d step %d: First = %+v,%v idx=%d", seed, step, cur, ok, s.Index())
					}
				} else {
					cur, ok := s.Last()
					if len(shadow) == 0 {
						if ok || cur != (scan.Entry{}) {
							t.Fatalf("seed %d step %d: empty Last = %+v,%v", seed, step, cur, ok)
						}
					} else if !ok || s.Index() != len(shadow)-1 || !sameEntry(cur, shadow[len(shadow)-1]) {
						t.Fatalf("seed %d step %d: Last = %+v,%v idx=%d", seed, step, cur, ok, s.Index())
					}
				}

			case 3: // SelectPath
				if len(shadow) > 0 && ops.Intn(4) != 0 {
					k := ops.Intn(len(shadow))
					p := shadow[k].Path
					if ops.Intn(2) == 0 {
						p = filepath.Join(filepath.Dir(p), ".", filepath.Base(p))
					}
					if !s.SelectPath(p) {
						t.Fatalf("seed %d step %d: SelectPath(%q) failed", seed, step, p)
					}
					if s.Index() != k {
						t.Fatalf("seed %d step %d: SelectPath idx=%d, want %d", seed, step, s.Index(), k)
					}
					if cur, ok := s.Current(); !ok || !sameEntry(cur, shadow[k]) {
						t.Fatalf("seed %d step %d: SelectPath current mismatch", seed, step)
					}
				} else {
					if s.SelectPath("/pics/definitely-missing.jpg") {
						t.Fatalf("seed %d step %d: SelectPath missing returned true", seed, step)
					}
					if cur, ok := s.Current(); ok != oldOK || s.Index() != oldIdx || (oldOK && !sameEntry(cur, oldCur)) {
						t.Fatalf("seed %d step %d: SelectPath missing changed state", seed, step)
					}
				}

			case 4: // SetMode toggle or same
				var target Mode
				if ops.Intn(2) == 0 {
					target = s.Mode()
				} else if s.Mode() == Ordered {
					target = Random
				} else {
					target = Ordered
				}
				got, ok := s.SetMode(target)
				if len(shadow) == 0 {
					if ok || got != (scan.Entry{}) {
						t.Fatalf("seed %d step %d: empty SetMode = %+v,%v", seed, step, got, ok)
					}
				} else {
					if !ok || !sameEntry(got, oldCur) {
						t.Fatalf("seed %d step %d: SetMode(%v) = %+v,%v; want %+v", seed, step, target, got, ok, oldCur)
					}
					if target != oldMode && s.Mode() != target {
						t.Fatalf("seed %d step %d: SetMode target %v, got mode %v", seed, step, target, s.Mode())
					}
					if cur, curOK := s.Current(); !curOK || !sameEntry(cur, oldCur) {
						t.Fatalf("seed %d step %d: SetMode changed current", seed, step)
					}
				}

			case 5: // SetWrap
				s.SetWrap(!s.Wrap())
				if s.Wrap() == oldWrap {
					t.Fatalf("seed %d step %d: SetWrap did not toggle", seed, step)
				}
				if cur, ok := s.Current(); ok != oldOK || s.Index() != oldIdx || (oldOK && !sameEntry(cur, oldCur)) {
					t.Fatalf("seed %d step %d: SetWrap changed current", seed, step)
				}

			case 6: // Update with a generated snapshot
				var newEntries []scan.Entry
				switch ops.Intn(7) {
				case 0:
					newEntries = cloneEntries(shadow)
				case 1:
					if len(shadow) > 0 && oldOK {
						for _, e := range shadow {
							if e.Path != oldCur.Path {
								newEntries = append(newEntries, e)
							}
						}
					} else {
						newEntries = cloneEntries(shadow)
					}
				case 2:
					if len(shadow) > 0 {
						cut := ops.Intn(len(shadow))
						newEntries = append(newEntries, shadow[:cut]...)
						newEntries = append(newEntries, shadow[cut+1:]...)
					}
				case 3:
					newEntries = cloneEntries(shadow)
					name := fmt.Sprintf("new%03d.jpg", counter)
					counter++
					newEntries = append(newEntries, scan.Entry{
						Path:    "/pics/" + name,
						Name:    name,
						Size:    int64(counter),
						ModTime: time.Unix(1800000000+int64(counter), 0),
					})
				case 4:
					newEntries = cloneEntries(shadow)
					ops.Shuffle(len(newEntries), func(i, j int) {
						newEntries[i], newEntries[j] = newEntries[j], newEntries[i]
					})
				case 5:
					if ops.Intn(4) == 0 {
						newEntries = nil
					} else {
						newEntries = cloneEntries(shadow)
					}
				case 6:
					newEntries = cloneEntries(shadow)
					if len(newEntries) > 0 && ops.Intn(2) == 0 {
						cut := ops.Intn(len(newEntries))
						newEntries = append(newEntries[:cut:cut], newEntries[cut+1:]...)
					}
					if len(newEntries) > 0 && ops.Intn(2) == 0 {
						ops.Shuffle(len(newEntries), func(i, j int) {
							newEntries[i], newEntries[j] = newEntries[j], newEntries[i]
						})
					}
					if len(newEntries) == 0 || ops.Intn(2) == 0 {
						name := fmt.Sprintf("extra%03d.jpg", counter)
						counter++
						newEntries = append(newEntries, scan.Entry{
							Path:    "/pics/" + name,
							Name:    name,
							Size:    int64(counter),
							ModTime: time.Unix(1800000000+int64(counter), 0),
						})
					}
				}

				got, ok := s.Update(newEntries)
				shadow = cloneEntries(newEntries)
				if s.Mode() != oldMode || s.Wrap() != oldWrap {
					t.Fatalf("seed %d step %d: Update changed mode/wrap from %v/%v to %v/%v",
						seed, step, oldMode, oldWrap, s.Mode(), s.Wrap())
				}
				if len(shadow) == 0 {
					if ok || got != (scan.Entry{}) || s.Index() != -1 {
						t.Fatalf("seed %d step %d: Update empty = %+v,%v idx=%d", seed, step, got, ok, s.Index())
					}
				} else {
					if !ok {
						t.Fatalf("seed %d step %d: Update non-empty returned false", seed, step)
					}
					if s.Index() < 0 || s.Index() >= len(shadow) || !sameEntry(got, shadow[s.Index()]) {
						t.Fatalf("seed %d step %d: Update current mismatch idx=%d", seed, step, s.Index())
					}
					if cur, curOK := s.Current(); !curOK || !sameEntry(cur, got) {
						t.Fatalf("seed %d step %d: Update Current mismatch", seed, step)
					}

					found := -1
					if oldOK {
						for i := range shadow {
							if shadow[i].Path == oldCur.Path {
								found = i
								break
							}
						}
					}
					if found >= 0 {
						if s.Index() != found || !sameEntry(got, oldCur) {
							t.Fatalf("seed %d step %d: Update did not stay on surviving path (idx %d want %d)",
								seed, step, s.Index(), found)
						}
					} else if oldMode == Ordered {
						wantIdx := oldIdx
						if wantIdx < 0 {
							wantIdx = 0
						}
						if wantIdx >= len(shadow) {
							wantIdx = len(shadow) - 1
						}
						if s.Index() != wantIdx {
							t.Fatalf("seed %d step %d: ordered Update vanished picked idx %d, want %d (old %d, n %d)",
								seed, step, s.Index(), wantIdx, oldIdx, len(shadow))
						}
					}
					if s.Mode() == Random {
						checkFreshCycleStart(t, s, s.Index())
					}
				}

			case 7: // Plain Next or Prev
				if ops.Intn(2) == 0 {
					s.Next()
				} else {
					s.Prev()
				}
			}

			checkInvariants(t, s, len(shadow))
		}
	}
}

func TestZeroValueSequence(t *testing.T) {
	var s Sequence
	checkInvariants(t, &s, 0)
	if s.Len() != 0 || s.Mode() != Ordered || s.Wrap() {
		t.Fatalf("zero value state len=%d mode=%v wrap=%v", s.Len(), s.Mode(), s.Wrap())
	}
	if _, ok := s.Next(); ok {
		t.Fatal("zero value Next ok")
	}
	if _, ok := s.Prev(); ok {
		t.Fatal("zero value Prev ok")
	}
	if _, ok := s.First(); ok {
		t.Fatal("zero value First ok")
	}
	if _, ok := s.Last(); ok {
		t.Fatal("zero value Last ok")
	}
	if s.SelectPath("/pics/img00.jpg") {
		t.Fatal("zero value SelectPath ok")
	}
	if _, ok := s.SetMode(Random); ok {
		t.Fatal("zero value SetMode ok")
	}

	entries := makeEntries(3)
	got, ok := s.Update(entries)
	if !ok || s.Index() != 0 || !sameEntry(got, entries[0]) {
		t.Fatalf("zero value Update = %+v,%v idx=%d", got, ok, s.Index())
	}
	if got, ok := s.SetMode(Random); !ok || !sameEntry(got, entries[0]) || s.Mode() != Random {
		t.Fatalf("zero value SetMode(Random) = %+v,%v mode=%v", got, ok, s.Mode())
	}
	checkInvariants(t, &s, 3)
	consumeRandomCycle(t, &s, 3)
}
