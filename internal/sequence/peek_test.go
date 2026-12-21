package sequence

import (
	"math"
	"math/rand"
	"reflect"
	"testing"

	"spixr/internal/scan"
)

type sequenceSnapshot struct {
	entries    []scan.Entry
	mode       Mode
	wrap       bool
	rng        *rand.Rand
	orderedIdx int
	history    []int
	cursor     int
	bag        []int
}

func snapshotSequence(s *Sequence) sequenceSnapshot {
	if s == nil {
		return sequenceSnapshot{}
	}
	return sequenceSnapshot{
		entries:    cloneEntries(s.entries),
		mode:       s.mode,
		wrap:       s.wrap,
		rng:        s.rng,
		orderedIdx: s.orderedIdx,
		history:    append([]int(nil), s.history...),
		cursor:     s.cursor,
		bag:        append([]int(nil), s.bag...),
	}
}

// assertPeekPure calls Peek and asserts that no observable state changed.
func assertPeekPure(t *testing.T, s *Sequence, dir, steps int) (scan.Entry, bool) {
	t.Helper()
	before := snapshotSequence(s)
	got, ok := s.Peek(dir, steps)
	after := snapshotSequence(s)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("Peek(%d, %d) mutated state:\nbefore: %+v\nafter:  %+v", dir, steps, before, after)
	}
	return got, ok
}

func referenceRandomPeek(hist []int, cursor int, bag []int, dir, steps int) (int, bool) {
	if dir > 0 {
		if cursor+steps < len(hist) {
			return hist[cursor+steps], true
		}
		k := steps - (len(hist) - 1 - cursor)
		if k >= 1 && k <= len(bag) {
			return bag[k-1], true
		}
		return 0, false
	}
	if cursor-steps >= 0 {
		return hist[cursor-steps], true
	}
	k := steps - cursor
	if k >= 1 && k <= len(bag) {
		return bag[len(bag)-k], true
	}
	return 0, false
}

func TestPeekInvalidAndEmpty(t *testing.T) {
	zero := scan.Entry{}

	var nilSeq *Sequence
	for _, dir := range []int{1, -1, 0, 2} {
		for _, steps := range []int{1, 2, 0, -1} {
			if e, ok := assertPeekPure(t, nilSeq, dir, steps); ok || e != zero {
				t.Fatalf("nil sequence Peek(%d,%d) = %+v,%v; want zero,false", dir, steps, e, ok)
			}
		}
	}

	var zeroSeq Sequence
	if e, ok := assertPeekPure(t, &zeroSeq, 1, 1); ok || e != zero {
		t.Fatalf("zero sequence Peek = %+v,%v; want zero,false", e, ok)
	}
	if e, ok := assertPeekPure(t, &zeroSeq, -1, 1); ok || e != zero {
		t.Fatalf("zero sequence Peek(-1) = %+v,%v; want zero,false", e, ok)
	}

	for _, mode := range []Mode{Ordered, Random} {
		for _, wrap := range []bool{false, true} {
			empty := New(nil, mode, wrap, rand.New(rand.NewSource(1)))
			for _, dir := range []int{1, -1, 0, 2, -2} {
				for _, steps := range []int{1, 2, 0, -1} {
					if e, ok := assertPeekPure(t, empty, dir, steps); ok || e != zero {
						t.Fatalf("mode %v empty Peek(%d,%d) = %+v,%v", mode, dir, steps, e, ok)
					}
				}
			}

			one := New(makeEntries(1), mode, wrap, rand.New(rand.NewSource(1)))
			for _, dir := range []int{1, -1, 0, 2, -2} {
				for _, steps := range []int{1, 2, 0, -1} {
					if e, ok := assertPeekPure(t, one, dir, steps); ok || e != zero {
						t.Fatalf("mode %v wrap %v n=1 Peek(%d,%d) = %+v,%v; want zero,false", mode, wrap, dir, steps, e, ok)
					}
				}
			}

			many := New(makeEntries(5), mode, wrap, rand.New(rand.NewSource(2)))
			for _, dir := range []int{0, 2, -2, 100, math.MinInt} {
				if e, ok := assertPeekPure(t, many, dir, 1); ok || e != zero {
					t.Fatalf("mode %v invalid dir %d Peek = %+v,%v", mode, dir, e, ok)
				}
			}
			for _, steps := range []int{0, -1, -10, math.MinInt} {
				if e, ok := assertPeekPure(t, many, 1, steps); ok || e != zero {
					t.Fatalf("mode %v invalid steps %d Peek(+1) = %+v,%v", mode, steps, e, ok)
				}
				if e, ok := assertPeekPure(t, many, -1, steps); ok || e != zero {
					t.Fatalf("mode %v invalid steps %d Peek(-1) = %+v,%v", mode, steps, e, ok)
				}
			}
			checkInvariants(t, many, 5)
		}
	}
}

func TestPeekOrdered(t *testing.T) {
	entries := makeEntries(4)
	zero := scan.Entry{}

	for _, wrap := range []bool{false, true} {
		for cur := 0; cur < len(entries); cur++ {
			s := New(entries, Ordered, wrap, rand.New(rand.NewSource(int64(cur))))
			if !s.SelectPath(entries[cur].Path) {
				t.Fatalf("SelectPath(%d) failed", cur)
			}
			for _, dir := range []int{1, -1} {
				for steps := 1; steps <= 11; steps++ {
					got, ok := assertPeekPure(t, s, dir, steps)
					raw := cur + dir*steps
					wantOK := true
					wantIdx := 0
					if wrap {
						wantIdx = ((raw % len(entries)) + len(entries)) % len(entries)
					} else if raw >= 0 && raw < len(entries) {
						wantIdx = raw
					} else {
						wantOK = false
					}

					if wantOK {
						if !ok || !sameEntry(got, entries[wantIdx]) {
							t.Fatalf("wrap=%v cur=%d dir=%d steps=%d: Peek = %+v,%v; want %+v,true",
								wrap, cur, dir, steps, got, ok, entries[wantIdx])
						}
					} else if ok || got != zero {
						t.Fatalf("wrap=%v cur=%d dir=%d steps=%d: Peek = %+v,%v; want zero,false",
							wrap, cur, dir, steps, got, ok)
					}
					if s.Index() != cur {
						t.Fatalf("Peek changed current index from %d to %d", cur, s.Index())
					}
				}

				// Huge step counts must not overflow.
				got, ok := assertPeekPure(t, s, dir, math.MaxInt)
				if wrap {
					delta := math.MaxInt % len(entries)
					wantIdx := (cur + dir*delta) % len(entries)
					if wantIdx < 0 {
						wantIdx += len(entries)
					}
					if !ok || !sameEntry(got, entries[wantIdx]) {
						t.Fatalf("wrap=%v cur=%d dir=%d MaxInt: Peek = %+v,%v; want idx %d",
							wrap, cur, dir, got, ok, wantIdx)
					}
				} else if ok || got != zero {
					t.Fatalf("wrap=false cur=%d dir=%d MaxInt: Peek = %+v,%v; want zero,false",
						cur, dir, got, ok)
				}
			}
			checkInvariants(t, s, len(entries))
		}
	}
}

func TestPeekRandomFormulaProperty(t *testing.T) {
	zero := scan.Entry{}
	for seed := 0; seed < 200; seed++ {
		n := 2 + seed%6
		entries := makeEntries(n)
		wrap := seed%2 == 0
		s := New(entries, Random, wrap, rand.New(rand.NewSource(int64(seed)+77)))
		ops := rand.New(rand.NewSource(int64(seed)*53 + 11))

		checkState := func(phase string) {
			t.Helper()
			for _, dir := range []int{1, -1} {
				maxSteps := len(s.history) + len(s.bag) + 3
				for steps := 1; steps <= maxSteps; steps++ {
					// Snapshot fields via Peek purity check; reference uses the
					// state values, which Peek must not alter.
					got, ok := assertPeekPure(t, s, dir, steps)
					wantIdx, wantOK := referenceRandomPeek(s.history, s.cursor, s.bag, dir, steps)
					if wantOK {
						if wantIdx < 0 || wantIdx >= n {
							t.Fatalf("seed %d %s: bad reference index %d", seed, phase, wantIdx)
						}
						if !ok || !sameEntry(got, entries[wantIdx]) {
							t.Fatalf("seed %d %s dir=%d steps=%d hist=%v cursor=%d bag=%v: Peek = %+v,%v; want idx %d (%+v)",
								seed, phase, dir, steps, s.history, s.cursor, s.bag, got, ok, wantIdx, entries[wantIdx])
						}
					} else if ok || got != zero {
						t.Fatalf("seed %d %s dir=%d steps=%d hist=%v cursor=%d bag=%v: Peek = %+v,%v; want zero,false",
							seed, phase, dir, steps, s.history, s.cursor, s.bag, got, ok)
					}
				}
			}
			checkInvariants(t, s, n)
		}

		checkState("fresh")
		for step := 0; step < 25; step++ {
			switch ops.Intn(7) {
			case 0, 1, 2:
				s.Next()
			case 3, 4:
				s.Prev()
			case 5:
				if ops.Intn(2) == 0 {
					s.First()
				} else {
					s.Last()
				}
			case 6:
				s.SetWrap(!s.Wrap())
			}
			checkState("step")
		}
	}
}

func TestPeekRandomExplicit(t *testing.T) {
	n := 5
	entries := makeEntries(n)

	t.Run("fresh forward and backward into bag", func(t *testing.T) {
		for _, wrap := range []bool{false, true} {
			s := New(entries, Random, wrap, rand.New(rand.NewSource(3)))
			startIdx := s.Index()
			bag := append([]int(nil), s.bag...)
			if len(bag) != n-1 {
				t.Fatalf("fresh bag length = %d, want %d", len(bag), n-1)
			}
			for steps := 1; steps <= n-1; steps++ {
				got, ok := assertPeekPure(t, s, 1, steps)
				if !ok || !sameEntry(got, entries[bag[steps-1]]) {
					t.Fatalf("wrap=%v fresh forward steps=%d: Peek = %+v,%v; want idx %d", wrap, steps, got, ok, bag[steps-1])
				}
				got, ok = assertPeekPure(t, s, -1, steps)
				if !ok || !sameEntry(got, entries[bag[len(bag)-steps]]) {
					t.Fatalf("wrap=%v fresh backward steps=%d: Peek = %+v,%v; want idx %d", wrap, steps, got, ok, bag[len(bag)-steps])
				}
			}
			if e, ok := assertPeekPure(t, s, 1, n); ok || e != (scan.Entry{}) {
				t.Fatalf("wrap=%v fresh forward past bag = %+v,%v; want zero,false", wrap, e, ok)
			}
			if e, ok := assertPeekPure(t, s, -1, n); ok || e != (scan.Entry{}) {
				t.Fatalf("wrap=%v fresh backward past bag = %+v,%v; want zero,false", wrap, e, ok)
			}
			if s.Index() != startIdx {
				t.Fatalf("Peek changed current index from %d to %d", startIdx, s.Index())
			}
		}
	})

	t.Run("after Next steps into history and bag", func(t *testing.T) {
		s := New(entries, Random, true, rand.New(rand.NewSource(5)))
		s.Next()
		s.Next()
		hist := append([]int(nil), s.history...)
		bag := append([]int(nil), s.bag...)
		if len(hist) != 3 || s.cursor != 2 || len(bag) != 2 {
			t.Fatalf("unexpected state hist=%v cursor=%d bag=%v", hist, s.cursor, s.bag)
		}

		// At the tip: forward goes straight into the bag.
		for steps := 1; steps <= len(bag); steps++ {
			got, ok := assertPeekPure(t, s, 1, steps)
			if !ok || !sameEntry(got, entries[bag[steps-1]]) {
				t.Fatalf("tip forward steps=%d: Peek = %+v,%v; want bag[%d]", steps, got, ok, steps-1)
			}
		}
		if e, ok := assertPeekPure(t, s, 1, len(bag)+1); ok || e != (scan.Entry{}) {
			t.Fatalf("tip forward past bag = %+v,%v; want zero,false", e, ok)
		}

		// Backward walks history, then goes into the bag tail.
		for steps := 1; steps <= n-1; steps++ {
			got, ok := assertPeekPure(t, s, -1, steps)
			var wantIdx int
			wantOK := true
			if steps <= s.cursor {
				wantIdx = hist[s.cursor-steps]
			} else {
				k := steps - s.cursor
				if k <= len(bag) {
					wantIdx = bag[len(bag)-k]
				} else {
					wantOK = false
				}
			}
			if wantOK {
				if !ok || !sameEntry(got, entries[wantIdx]) {
					t.Fatalf("tip backward steps=%d: Peek = %+v,%v; want idx %d", steps, got, ok, wantIdx)
				}
			} else if ok || got != (scan.Entry{}) {
				t.Fatalf("tip backward steps=%d: Peek = %+v,%v; want zero,false", steps, got, ok)
			}
		}

		// Move mid-history: future history is replayed before the bag.
		s.Prev() // cursor 1
		if s.cursor != 1 {
			t.Fatalf("cursor = %d, want 1", s.cursor)
		}
		got, ok := assertPeekPure(t, s, 1, 1)
		if !ok || !sameEntry(got, entries[hist[2]]) {
			t.Fatalf("mid-history forward 1 = %+v,%v; want history[2] idx %d", got, ok, hist[2])
		}
		got, ok = assertPeekPure(t, s, 1, 2)
		if !ok || !sameEntry(got, entries[bag[0]]) {
			t.Fatalf("mid-history forward 2 = %+v,%v; want bag[0] idx %d", got, ok, bag[0])
		}
		got, ok = assertPeekPure(t, s, -1, 1)
		if !ok || !sameEntry(got, entries[hist[0]]) {
			t.Fatalf("mid-history backward 1 = %+v,%v; want history[0] idx %d", got, ok, hist[0])
		}
		got, ok = assertPeekPure(t, s, -1, 2)
		if !ok || !sameEntry(got, entries[bag[len(bag)-1]]) {
			t.Fatalf("mid-history backward 2 = %+v,%v; want bag tail idx %d", got, ok, bag[len(bag)-1])
		}
		got, ok = assertPeekPure(t, s, -1, 3)
		if !ok || !sameEntry(got, entries[bag[len(bag)-2]]) {
			t.Fatalf("mid-history backward 3 = %+v,%v; want bag[-2] idx %d", got, ok, bag[len(bag)-2])
		}
		if e, ok := assertPeekPure(t, s, -1, 4); ok || e != (scan.Entry{}) {
			t.Fatalf("mid-history backward past bag = %+v,%v; want zero,false", e, ok)
		}
	})

	t.Run("finished cycle and wrapped cycle", func(t *testing.T) {
		s := New(entries, Random, true, rand.New(rand.NewSource(8)))
		for i := 1; i < n; i++ {
			if _, ok := s.Next(); !ok {
				t.Fatalf("Next %d failed", i)
			}
		}
		if len(s.bag) != 0 || len(s.history) != n || s.cursor != n-1 {
			t.Fatalf("cycle end state hist=%v cursor=%d bag=%v", s.history, s.cursor, s.bag)
		}
		hist := append([]int(nil), s.history...)

		// Crossing the empty bag would need a reshuffle: false even with wrap.
		if e, ok := assertPeekPure(t, s, 1, 1); ok || e != (scan.Entry{}) {
			t.Fatalf("finished cycle forward = %+v,%v; want zero,false", e, ok)
		}
		for steps := 1; steps <= n-1; steps++ {
			got, ok := assertPeekPure(t, s, -1, steps)
			if !ok || !sameEntry(got, entries[hist[len(hist)-1-steps]]) {
				t.Fatalf("finished cycle backward steps=%d = %+v,%v; want history idx %d",
					steps, got, ok, hist[len(hist)-1-steps])
			}
		}
		if e, ok := assertPeekPure(t, s, -1, n); ok || e != (scan.Entry{}) {
			t.Fatalf("finished cycle backward past start = %+v,%v; want zero,false", e, ok)
		}

		// Exactly one Next starts a refilled cycle: peek into its bag.
		first, ok := s.Next()
		if !ok {
			t.Fatal("Next into new cycle failed")
		}
		if !sameEntry(first, entries[s.Index()]) {
			t.Fatal("Next entry mismatch")
		}
		if len(s.bag) != n-1 || len(s.history) != n+1 {
			t.Fatalf("new cycle state hist=%v cursor=%d bag=%v", s.history, s.cursor, s.bag)
		}
		bag := append([]int(nil), s.bag...)
		got, ok := assertPeekPure(t, s, 1, 1)
		if !ok || !sameEntry(got, entries[bag[0]]) {
			t.Fatalf("new cycle forward 1 = %+v,%v; want bag[0] idx %d", got, ok, bag[0])
		}
		got, ok = assertPeekPure(t, s, -1, 1)
		if !ok || !sameEntry(got, entries[hist[n-1]]) {
			t.Fatalf("new cycle backward 1 = %+v,%v; want previous cycle last idx %d", got, ok, hist[n-1])
		}
		got, ok = assertPeekPure(t, s, -1, n+1)
		if !ok || !sameEntry(got, entries[bag[len(bag)-1]]) {
			t.Fatalf("new cycle backward n+1 = %+v,%v; want bag tail idx %d", got, ok, bag[len(bag)-1])
		}
		if e, ok := assertPeekPure(t, s, -1, n+1+len(bag)); ok || e != (scan.Entry{}) {
			t.Fatalf("new cycle backward past bag = %+v,%v; want zero,false", e, ok)
		}
	})
}

func runPeekSetup(s *Sequence, seed int) {
	ops := rand.New(rand.NewSource(int64(seed)*13 + 3))
	steps := 3 + seed%9
	for i := 0; i < steps; i++ {
		switch ops.Intn(6) {
		case 0, 1:
			s.Next()
		case 2:
			s.Prev()
		case 3:
			s.First()
		case 4:
			s.Last()
		case 5:
			idx := ops.Intn(s.Len())
			s.SelectPath(s.entries[idx].Path)
		}
	}
}

func TestPeekMatchesActualNavigation(t *testing.T) {
	// Ordered: both wrap settings.
	entries5 := makeEntries(5)
	for _, wrap := range []bool{false, true} {
		for cur := 0; cur < len(entries5); cur++ {
			s := New(entries5, Ordered, wrap, rand.New(rand.NewSource(1)))
			s.SelectPath(entries5[cur].Path)
			for _, dir := range []int{1, -1} {
				for steps := 1; steps <= 12; steps++ {
					peek, ok := assertPeekPure(t, s, dir, steps)
					control := New(entries5, Ordered, wrap, rand.New(rand.NewSource(1)))
					control.SelectPath(entries5[cur].Path)
					allOK := true
					var last scan.Entry
					for i := 0; i < steps; i++ {
						if dir > 0 {
							last, allOK = control.Next()
						} else {
							last, allOK = control.Prev()
						}
						if !allOK {
							break
						}
					}
					if ok {
						if !allOK || !sameEntry(last, peek) {
							t.Fatalf("ordered wrap=%v cur=%d dir=%d steps=%d: Peek=%+v,true but actual=%+v (allOK=%v)",
								wrap, cur, dir, steps, peek, last, allOK)
						}
					} else if allOK {
						t.Fatalf("ordered wrap=%v cur=%d dir=%d steps=%d: Peek false but actual succeeded with %+v",
							wrap, cur, dir, steps, last)
					}
				}
			}
		}
	}

	// Random with wrap on: every successful peek must match repeated moves.
	for seed := 0; seed < 50; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		probeRNG := int64(seed) + 50
		probe := New(entries, Random, true, rand.New(rand.NewSource(probeRNG)))
		runPeekSetup(probe, seed)

		for _, dir := range []int{1, -1} {
			for steps := 1; steps <= n+2; steps++ {
				peek, ok := assertPeekPure(t, probe, dir, steps)
				if !ok {
					continue
				}
				control := New(entries, Random, true, rand.New(rand.NewSource(probeRNG)))
				runPeekSetup(control, seed)
				allOK := true
				var last scan.Entry
				for i := 0; i < steps; i++ {
					if dir > 0 {
						last, allOK = control.Next()
					} else {
						last, allOK = control.Prev()
					}
					if !allOK {
						break
					}
				}
				if !allOK || !sameEntry(last, peek) {
					t.Fatalf("random wrap=true seed=%d dir=%d steps=%d: Peek=%+v,true but actual=%+v allOK=%v",
						seed, dir, steps, peek, last, allOK)
				}
			}
		}
	}

	// Random with wrap off: forward peeks always match Next; backward peeks
	// within history match Prev (bag-tail peeks are lookahead only).
	for seed := 0; seed < 50; seed++ {
		n := 2 + seed%5
		entries := makeEntries(n)
		probeRNG := int64(seed) + 500
		probe := New(entries, Random, false, rand.New(rand.NewSource(probeRNG)))
		runPeekSetup(probe, seed)

		checkWithActual := func(dir, steps int, peek scan.Entry) {
			t.Helper()
			control := New(entries, Random, false, rand.New(rand.NewSource(probeRNG)))
			runPeekSetup(control, seed)
			var last scan.Entry
			ok := true
			for i := 0; i < steps; i++ {
				if dir > 0 {
					last, ok = control.Next()
				} else {
					last, ok = control.Prev()
				}
				if !ok {
					break
				}
			}
			if !ok || !sameEntry(last, peek) {
				t.Fatalf("random wrap=false seed=%d dir=%d steps=%d: Peek=%+v but actual=%+v ok=%v",
					seed, dir, steps, peek, last, ok)
			}
		}

		for steps := 1; steps <= n+2; steps++ {
			if peek, ok := assertPeekPure(t, probe, 1, steps); ok {
				checkWithActual(1, steps, peek)
			}
		}
		for steps := 1; steps <= probe.cursor; steps++ {
			if peek, ok := assertPeekPure(t, probe, -1, steps); ok {
				checkWithActual(-1, steps, peek)
			}
		}
	}
}

func TestPeekDoesNotMutateStateOrConsumeRNG(t *testing.T) {
	entries := makeEntries(6)

	for _, mode := range []Mode{Ordered, Random} {
		seed := int64(12345)
		s := New(entries, mode, true, rand.New(rand.NewSource(seed)))
		control := New(entries, mode, true, rand.New(rand.NewSource(seed)))

		// Put both sequences into a nontrivial state.
		for _, op := range []string{"next", "next", "next", "prev", "next"} {
			switch op {
			case "next":
				s.Next()
				control.Next()
			case "prev":
				s.Prev()
				control.Prev()
			}
		}
		before := snapshotSequence(s)
		rngBefore := s.rng
		for _, dir := range []int{1, -1, 0, 2, -2} {
			for _, steps := range []int{-3, 0, 1, 2, 3, 5, 8, 20, math.MaxInt} {
				s.Peek(dir, steps)
			}
		}
		after := snapshotSequence(s)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("mode %v: Peek mutated state:\nbefore: %+v\nafter:  %+v", mode, before, after)
		}
		if s.rng != rngBefore {
			t.Fatalf("mode %v: Peek replaced RNG pointer", mode)
		}

		// Subsequent operations must match the control sequence exactly,
		// including fixed-seed random draws.
		ops := rand.New(rand.NewSource(999))
		for i := 0; i < 120; i++ {
			// Interleave peeks on s only.
			s.Peek(1, i%9+1)
			s.Peek(-1, i%7+1)

			var e1, e2 scan.Entry
			var ok1, ok2 bool
			switch ops.Intn(6) {
			case 0, 1, 2:
				e1, ok1 = s.Next()
				e2, ok2 = control.Next()
			case 3:
				e1, ok1 = s.Prev()
				e2, ok2 = control.Prev()
			case 4:
				idx := ops.Intn(len(entries))
				ok1 = s.SelectPath(entries[idx].Path)
				ok2 = control.SelectPath(entries[idx].Path)
				e1, _ = s.Current()
				e2, _ = control.Current()
			case 5:
				wrap := ops.Intn(2) == 0
				s.SetWrap(wrap)
				control.SetWrap(wrap)
				e1, _ = s.Current()
				e2, _ = control.Current()
				ok1, ok2 = true, true
			}

			if ok1 != ok2 || s.Index() != control.Index() || !sameEntry(e1, e2) {
				t.Fatalf("mode %v step %d: divergence after Peek: ok=%v/%v idx=%d/%d entries=%+v/%+v",
					mode, i, ok1, ok2, s.Index(), control.Index(), e1, e2)
			}
			cur1, curOK1 := s.Current()
			cur2, curOK2 := control.Current()
			if curOK1 != curOK2 || (curOK1 && !sameEntry(cur1, cur2)) {
				t.Fatalf("mode %v step %d: current divergence", mode, i)
			}

			// Compare all non-RNG-pointer state fields as well.
			snap1 := snapshotSequence(s)
			snap2 := snapshotSequence(control)
			snap1.rng = nil
			snap2.rng = nil
			if !reflect.DeepEqual(snap1, snap2) {
				t.Fatalf("mode %v step %d: internal state diverged:\npeeked:  %+v\ncontrol: %+v", mode, i, snap1, snap2)
			}
		}
	}
}
