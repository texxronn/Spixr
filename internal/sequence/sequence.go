// Package sequence provides navigation state over a snapshot of sorted image
// entries, either in sorted order or in a random shuffle-bag order with
// history.
package sequence

import (
	"math/rand"
	"path/filepath"
	"time"

	"spixr/internal/scan"
)

// Mode selects how a Sequence traverses its entries.
type Mode int

const (
	// Ordered visits entries in their sorted order.
	Ordered Mode = iota
	// Random visits entries in shuffled cycles, showing every entry once per
	// cycle.
	Random
)

// Sequence is navigation state over a snapshot of image entries.
//
// The zero value is usable as an empty Ordered sequence, but New should
// normally be used to provide entries and an RNG. A Sequence is not safe for
// concurrent use.
type Sequence struct {
	entries []scan.Entry
	mode    Mode
	wrap    bool
	rng     *rand.Rand

	// orderedIdx is the current index into entries while mode is Ordered.
	orderedIdx int

	// Random-mode state.
	//
	// history holds the indices of random selections in chronological order
	// (with backward wraps prepended). cursor points at the current selection
	// within history. bag holds the indices not yet drawn in the current cycle,
	// with the next forward draw at bag[0] and the next backward wrap draw at
	// bag[len(bag)-1].
	history []int
	cursor  int
	bag     []int
}

// New creates a Sequence over entries.
//
// In Ordered mode the sequence starts at entries[0]. In Random mode it starts
// at a uniformly random entry and places the remaining entries in a shuffled
// bag. The entries slice is copied defensively. If rng is nil, a time-seeded
// generator is used. Unknown mode values are treated as Ordered.
func New(entries []scan.Entry, mode Mode, wrap bool, rng *rand.Rand) *Sequence {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	s := &Sequence{
		entries:    append([]scan.Entry(nil), entries...),
		mode:       normalizeMode(mode),
		wrap:       wrap,
		rng:        rng,
		orderedIdx: -1,
	}
	n := len(s.entries)
	if n == 0 {
		return s
	}
	if s.mode == Random {
		s.resetRandomCycleAt(s.rng.Intn(n))
	} else {
		s.orderedIdx = 0
	}
	return s
}

// Len returns the number of entries in the current snapshot.
func (s *Sequence) Len() int { return len(s.entries) }

// Mode returns the current navigation mode.
func (s *Sequence) Mode() Mode { return s.mode }

// Wrap reports whether Next and Prev wrap around at sequence boundaries.
func (s *Sequence) Wrap() bool { return s.wrap }

// SetWrap enables or disables wrapping for subsequent navigation.
func (s *Sequence) SetWrap(wrap bool) { s.wrap = wrap }

// Current returns the current entry and true, or the zero entry and false if
// the snapshot is empty.
func (s *Sequence) Current() (scan.Entry, bool) {
	idx := s.currentIndex()
	if idx < 0 {
		return scan.Entry{}, false
	}
	return s.entries[idx], true
}

// Index returns the current entry's index in the original entries slice, or -1
// if the snapshot is empty.
func (s *Sequence) Index() int { return s.currentIndex() }

// Peek returns the entry that would be reached by moving steps positions in
// direction dir (+1 forward/Next, -1 backward/Prev) without changing the
// sequence state, history, bag, cursor, or consuming any RNG.
//
// It returns false for a nil or empty sequence, a sequence with one entry,
// steps < 1, or an invalid dir.
//
// In Ordered mode it projects through wrap when enabled. In Random mode it
// only looks at existing future/previous history and the remaining items in
// the current bag; it never refills or reshuffles the bag, so peeking past the
// end of the current bag returns false even when wrap is enabled.
func (s *Sequence) Peek(dir, steps int) (scan.Entry, bool) {
	if s == nil || steps < 1 || (dir != 1 && dir != -1) {
		return scan.Entry{}, false
	}
	n := len(s.entries)
	if n <= 1 {
		return scan.Entry{}, false
	}

	if s.mode != Random {
		cur := s.currentIndex()
		if cur < 0 {
			return scan.Entry{}, false
		}
		target := 0
		if s.wrap {
			delta := steps % n
			target = (cur + dir*delta) % n
			if target < 0 {
				target += n
			}
		} else if dir > 0 {
			if steps > n-1-cur {
				return scan.Entry{}, false
			}
			target = cur + steps
		} else {
			if steps > cur {
				return scan.Entry{}, false
			}
			target = cur - steps
		}
		if target < 0 || target >= n {
			return scan.Entry{}, false
		}
		return s.entries[target], true
	}

	// Random mode: pure lookahead over history and the current bag.
	histPos := s.cursor
	if histPos < 0 || histPos >= len(s.history) {
		return scan.Entry{}, false
	}
	hist := s.history
	var idx int

	if dir > 0 {
		remaining := len(hist) - 1 - histPos
		if steps <= remaining {
			idx = hist[histPos+steps]
		} else {
			k := steps - remaining
			if k < 1 || k > len(s.bag) {
				return scan.Entry{}, false
			}
			idx = s.bag[k-1]
		}
	} else {
		if steps <= histPos {
			idx = hist[histPos-steps]
		} else {
			k := steps - histPos
			if k < 1 || k > len(s.bag) {
				return scan.Entry{}, false
			}
			idx = s.bag[len(s.bag)-k]
		}
	}

	if idx < 0 || idx >= n {
		return scan.Entry{}, false
	}
	return s.entries[idx], true
}

// Next moves to the next entry and returns it with true. It returns the
// current entry with false if the snapshot is empty, has a single entry, or the
// sequence is at a boundary with wrapping disabled.
func (s *Sequence) Next() (scan.Entry, bool) {
	n := len(s.entries)
	if n == 0 {
		return scan.Entry{}, false
	}
	if n == 1 {
		return s.entries[0], false
	}
	if s.mode == Random {
		return s.nextRandom()
	}
	return s.nextOrdered()
}

// Prev moves to the previous entry and returns it with true. It returns the
// current entry with false if the snapshot is empty, has a single entry, or the
// sequence is at a boundary with wrapping disabled.
func (s *Sequence) Prev() (scan.Entry, bool) {
	n := len(s.entries)
	if n == 0 {
		return scan.Entry{}, false
	}
	if n == 1 {
		return s.entries[0], false
	}
	if s.mode == Random {
		return s.prevRandom()
	}
	return s.prevOrdered()
}

// First jumps to the first entry in sorted order and returns it with true, or
// the zero entry with false if the snapshot is empty. In Random mode this
// resets the random cycle so the first entry is its first item; in Ordered mode
// it simply moves the cursor.
func (s *Sequence) First() (scan.Entry, bool) {
	n := len(s.entries)
	if n == 0 {
		return scan.Entry{}, false
	}
	if s.mode == Random {
		s.resetRandomCycleAt(0)
	} else {
		s.orderedIdx = 0
	}
	return s.entries[0], true
}

// Last jumps to the last entry in sorted order and returns it with true, or
// the zero entry with false if the snapshot is empty. In Random mode this
// resets the random cycle so the last entry is its first item; in Ordered mode
// it simply moves the cursor.
func (s *Sequence) Last() (scan.Entry, bool) {
	n := len(s.entries)
	if n == 0 {
		return scan.Entry{}, false
	}
	if s.mode == Random {
		s.resetRandomCycleAt(n - 1)
	} else {
		s.orderedIdx = n - 1
	}
	return s.entries[n-1], true
}

// SelectPath jumps to the entry with the exact given path and reports whether
// it was found. Paths are compared after making them absolute and cleaning
// them, so harmless syntactic differences ("/a/./b.jpg" vs "/a/b.jpg") still
// match. In Random mode selecting an entry resets the random cycle around it;
// in Ordered mode it simply moves the cursor.
func (s *Sequence) SelectPath(path string) bool {
	if len(s.entries) == 0 || path == "" {
		return false
	}
	idx := findPathIndex(s.entries, path)
	if idx < 0 {
		return false
	}
	if s.mode == Random {
		s.resetRandomCycleAt(idx)
	} else {
		s.orderedIdx = idx
	}
	return true
}

// SetMode switches between Ordered and Random mode while keeping the current
// entry selected.
//
// Switching Ordered to Random starts a fresh cycle with the current entry as
// its first item. Switching Random to Ordered selects the current entry's
// sorted index. Setting the mode that is already active is a no-op. If the
// snapshot is empty, SetMode returns the zero entry and false.
func (s *Sequence) SetMode(mode Mode) (scan.Entry, bool) {
	if len(s.entries) == 0 {
		return scan.Entry{}, false
	}
	mode = normalizeMode(mode)
	if mode == s.mode {
		return s.Current()
	}

	curIdx := s.currentIndex()
	if curIdx < 0 {
		return scan.Entry{}, false
	}

	if mode == Random {
		// Ordered -> Random: keep the current image as the first cycle item.
		s.mode = Random
		s.resetRandomCycleAt(curIdx)
		return s.entries[curIdx], true
	}

	// Random -> Ordered: select the current image's sorted index.
	s.mode = Ordered
	s.orderedIdx = curIdx
	s.history = nil
	s.cursor = 0
	s.bag = nil
	return s.entries[curIdx], true
}

// Update replaces the snapshot and returns the resulting current entry.
//
// If the current path still exists in entries, the sequence stays on it (in
// Ordered mode using its new index, in Random mode resetting a fresh cycle
// around it). If it vanished, Ordered mode selects the entry at the old sorted
// index clamped to the new length, while Random mode picks a random entry and
// starts a fresh cycle. If entries is empty, Update returns the zero entry and
// false. Mode and wrap settings are preserved.
func (s *Sequence) Update(entries []scan.Entry) (scan.Entry, bool) {
	newEntries := append([]scan.Entry(nil), entries...)
	n := len(newEntries)

	oldLen := len(s.entries)
	curIdx := s.currentIndex()
	var curPath string
	if oldLen > 0 && curIdx >= 0 {
		curPath = s.entries[curIdx].Path
	}

	s.entries = newEntries
	if n == 0 {
		s.orderedIdx = -1
		s.history = nil
		s.cursor = 0
		s.bag = nil
		return scan.Entry{}, false
	}

	found := -1
	if oldLen > 0 && curPath != "" {
		found = findPathIndex(newEntries, curPath)
	}

	if s.mode == Random {
		idx := found
		if idx < 0 {
			s.ensureRNG()
			idx = s.rng.Intn(n)
		}
		s.resetRandomCycleAt(idx)
		return s.entries[idx], true
	}

	idx := found
	if idx < 0 {
		idx = curIdx
		if idx < 0 {
			idx = 0
		}
		if idx >= n {
			idx = n - 1
		}
	}
	s.orderedIdx = idx
	s.history = nil
	s.cursor = 0
	s.bag = nil
	return s.entries[idx], true
}

func normalizeMode(mode Mode) Mode {
	if mode == Random {
		return Random
	}
	return Ordered
}

func (s *Sequence) currentIndex() int {
	if len(s.entries) == 0 {
		return -1
	}
	if s.mode == Random {
		if len(s.history) == 0 || s.cursor < 0 || s.cursor >= len(s.history) {
			return -1
		}
		return s.history[s.cursor]
	}
	if s.orderedIdx < 0 || s.orderedIdx >= len(s.entries) {
		return -1
	}
	return s.orderedIdx
}

func (s *Sequence) nextOrdered() (scan.Entry, bool) {
	n := len(s.entries)
	if s.orderedIdx < n-1 {
		s.orderedIdx++
		return s.entries[s.orderedIdx], true
	}
	if s.wrap {
		s.orderedIdx = 0
		return s.entries[0], true
	}
	return s.entries[s.orderedIdx], false
}

func (s *Sequence) prevOrdered() (scan.Entry, bool) {
	if s.orderedIdx > 0 {
		s.orderedIdx--
		return s.entries[s.orderedIdx], true
	}
	if s.wrap {
		s.orderedIdx = len(s.entries) - 1
		return s.entries[s.orderedIdx], true
	}
	return s.entries[s.orderedIdx], false
}

func (s *Sequence) nextRandom() (scan.Entry, bool) {
	// If the cursor is not at the tip, replay already visited history first.
	if s.cursor < len(s.history)-1 {
		s.cursor++
		return s.entries[s.history[s.cursor]], true
	}

	// At the tip of history. With wrap off, a finished cycle is a boundary.
	if len(s.bag) == 0 && !s.wrap {
		return s.entries[s.history[s.cursor]], false
	}

	from := s.history[s.cursor]
	idx := s.drawNextFromBag(from)
	return s.entries[idx], true
}

func (s *Sequence) prevRandom() (scan.Entry, bool) {
	if s.cursor > 0 {
		s.cursor--
		return s.entries[s.history[s.cursor]], true
	}

	if !s.wrap {
		return s.entries[s.history[0]], false
	}

	// At the start of history with wrap on: pull from the current bag and
	// prepend it to history so that Next replays back to where we were.
	from := s.history[0]
	s.pullPrevFromBag(from)
	return s.entries[s.history[0]], true
}

// resetRandomCycleAt makes idx the current entry and the first item of a fresh
// random cycle, with all other entries shuffled into the bag.
func (s *Sequence) resetRandomCycleAt(idx int) {
	s.ensureRNG()
	n := len(s.entries)
	if n == 0 {
		s.history = nil
		s.cursor = 0
		s.bag = nil
		return
	}
	if idx < 0 || idx >= n {
		idx = 0
	}
	s.history = []int{idx}
	s.cursor = 0

	rest := make([]int, 0, n-1)
	for i := 0; i < n; i++ {
		if i != idx {
			rest = append(rest, i)
		}
	}
	s.shuffleInts(rest)
	s.bag = rest
}

// drawNextFromBag pops the next forward item from the bag, refilling it when
// empty. It appends the item to history and moves the cursor to the new tip.
func (s *Sequence) drawNextFromBag(from int) int {
	n := len(s.entries)
	if len(s.bag) == 0 {
		s.refillBag(from)
	}

	// Normally the current item is never in the bag at the tip. Guard against
	// an immediate repeat defensively if that invariant is ever violated.
	if n > 1 && len(s.bag) > 0 && s.bag[0] == from {
		swapIdx := -1
		for i := 1; i < len(s.bag); i++ {
			if s.bag[i] != from {
				swapIdx = i
				break
			}
		}
		if swapIdx >= 0 {
			s.bag[0], s.bag[swapIdx] = s.bag[swapIdx], s.bag[0]
		} else {
			s.bag = nil
			s.refillBag(from)
		}
	}

	item := s.bag[0]
	s.bag = s.bag[1:]
	s.history = append(s.history, item)
	s.cursor = len(s.history) - 1
	return item
}

// pullPrevFromBag takes the last remaining item from the bag (refilling it
// first when empty), avoiding an immediate repeat of from when possible, and
// prepends it to history. The cursor stays at 0.
func (s *Sequence) pullPrevFromBag(from int) {
	n := len(s.entries)
	if n <= 1 {
		return
	}

	if len(s.bag) == 0 {
		s.refillBag(from)
		reverseInts(s.bag)
	}

	// If the tail would repeat the current entry, prefer another remaining
	// item. This can happen only after multiple cycles when the history spans
	// cycle boundaries, but keeping the no-immediate-repeat property is cheap.
	if len(s.bag) > 0 && s.bag[len(s.bag)-1] == from {
		swapIdx := -1
		for i := len(s.bag) - 2; i >= 0; i-- {
			if s.bag[i] != from {
				swapIdx = i
				break
			}
		}
		if swapIdx >= 0 {
			last := len(s.bag) - 1
			s.bag[last], s.bag[swapIdx] = s.bag[swapIdx], s.bag[last]
		} else {
			// The bag holds only the current image. Discard it and refill so
			// the backward wrap still moves to a different entry.
			s.bag = nil
			s.refillBag(from)
			reverseInts(s.bag)
		}
	}

	last := len(s.bag) - 1
	item := s.bag[last]
	s.bag = s.bag[:last]
	s.history = append([]int{item}, s.history...)
}

// refillBag replaces the bag with a uniformly shuffled permutation of all
// entry indices whose first item is not avoid (when n > 1).
func (s *Sequence) refillBag(avoid int) {
	s.ensureRNG()
	n := len(s.entries)
	if n <= 0 {
		s.bag = nil
		return
	}
	if n == 1 {
		s.bag = []int{0}
		return
	}
	if avoid < 0 || avoid >= n {
		// No valid exclusion was supplied; use a plain uniform shuffle.
		perm := make([]int, n)
		for i := range perm {
			perm[i] = i
		}
		s.shuffleInts(perm)
		s.bag = perm
		return
	}

	// Pick the first item uniformly from the n-1 indices other than avoid.
	first := s.rng.Intn(n - 1)
	if first >= avoid {
		first++
	}
	rest := make([]int, 0, n-1)
	for i := 0; i < n; i++ {
		if i != first {
			rest = append(rest, i)
		}
	}
	s.shuffleInts(rest)

	perm := make([]int, 0, n)
	perm = append(perm, first)
	perm = append(perm, rest...)
	s.bag = perm
}

func (s *Sequence) shuffleInts(a []int) {
	s.ensureRNG()
	// Fisher-Yates shuffle.
	for i := len(a) - 1; i > 0; i-- {
		j := s.rng.Intn(i + 1)
		a[i], a[j] = a[j], a[i]
	}
}

func (s *Sequence) ensureRNG() {
	if s.rng == nil {
		s.rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
}

func reverseInts(a []int) {
	for i, j := 0, len(a)-1; i < j; i, j = i+1, j-1 {
		a[i], a[j] = a[j], a[i]
	}
}

func findPathIndex(entries []scan.Entry, path string) int {
	if path == "" {
		return -1
	}
	target := cleanAbs(path)
	for i := range entries {
		p := entries[i].Path
		if p == "" {
			continue
		}
		if p == path || p == target || cleanAbs(p) == target {
			return i
		}
	}
	return -1
}

func cleanAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}
