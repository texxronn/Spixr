package web

import (
	cryptorand "crypto/rand"
	"encoding/binary"
	"fmt"
	"math/rand"
	"path/filepath"
	"sync"
	"time"

	"spixr/internal/scan"
	"spixr/internal/sequence"
)

type toastJSON struct {
	Text  string `json:"text"`
	Error bool   `json:"error"`
}

type currentJSON struct {
	Name      string  `json:"name"`
	Dir       string  `json:"dir"`
	Index     int     `json:"index"`
	Count     int     `json:"count"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Rotation  int     `json:"rotation"`
	Format    string  `json:"format"`
	SizeBytes int64   `json:"size_bytes"`
	MTime     string  `json:"mtime"`
	CTime     string  `json:"ctime"`
	ImageURL  string  `json:"image_url"`
	PrevURL   *string `json:"prev_url"`
	NextURL   *string `json:"next_url"`
}

type orderJSON struct {
	Mode string `json:"mode"`
	Sort string `json:"sort"`
	Wrap bool   `json:"wrap"`
}

type settingsJSON struct {
	FitUpscale    bool   `json:"fit_upscale"`
	Resample      string `json:"resample"`
	Background    string `json:"background"`
	ShowInfo      bool   `json:"show_info"`
	PrefetchCount int    `json:"prefetch_count"`
}

type stateJSON struct {
	Session    string       `json:"session"`
	Revision   int64        `json:"revision"`
	Snapshot   int64        `json:"snapshot"`
	Folder     string       `json:"folder"`
	Current    *currentJSON `json:"current"`
	Order      orderJSON    `json:"order"`
	Empty      bool         `json:"empty"`
	AllFailed  bool         `json:"all_failed"`
	FirstError string       `json:"first_error"`
	Settings   settingsJSON `json:"settings"`
	Toast      *toastJSON   `json:"toast"`
}

type actionRequest struct {
	Action string `json:"action"`
	Value  string `json:"value"`
	Delta  int    `json:"delta"`
}

type session struct {
	mu     sync.Mutex
	server *Server
	id     string

	folder      string
	entries     []scan.Entry
	seq         *sequence.Sequence
	rng         *rand.Rand
	currentSort string
	snapshot    int64
	revision    int64

	rotations map[string]int
	failed    map[string]string
	firstFail string
	allFailed bool
	metas     map[string]imageMeta

	// lastUsed and useSeq are guarded by server.mu, not session.mu.
	lastUsed time.Time
	useSeq   uint64
}

const (
	defaultSessionTTL  = 30 * time.Minute
	defaultMaxSessions = 16
)

func randomSeed() int64 {
	var b [8]byte
	if _, err := cryptorand.Read(b[:]); err == nil {
		return int64(binary.LittleEndian.Uint64(b[:]))
	}
	return time.Now().UnixNano()
}

func (s *Server) buildSession(entries []scan.Entry, initialPath string) *session {
	rng := rand.New(rand.NewSource(randomSeed()))
	sortName := s.cfg.Sort
	if sortName == "" {
		sortName = "natural"
	}
	mode := sequence.Ordered
	if s.cfg.Mode == "random" {
		mode = sequence.Random
	}
	entriesCopy := append([]scan.Entry(nil), entries...)
	seq := sequence.New(entriesCopy, mode, s.cfg.Wrap, rng)
	if initialPath != "" {
		seq.SelectPath(initialPath)
	}
	sess := &session{
		server:      s,
		folder:      s.startDir,
		entries:     entriesCopy,
		seq:         seq,
		rng:         rng,
		currentSort: sortName,
		snapshot:    1,
		revision:    1,
		rotations:   make(map[string]int),
		failed:      make(map[string]string),
		metas:       make(map[string]imageMeta),
	}
	if len(entriesCopy) > 0 {
		sess.validateCurrentLocked(1)
	}
	return sess
}

// createSession builds a session from the startup snapshot and inserts it in
// the session table, purging expired sessions and evicting the LRU entry when
// necessary.
func (s *Server) createSession() (*session, error) {
	sess := s.buildSession(s.startupEntries, s.initialPath)

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for id, existing := range s.sessions {
		if now.Sub(existing.lastUsed) >= s.sessionTTL {
			delete(s.sessions, id)
		}
	}
	maxSessions := s.maxSessions
	if maxSessions <= 0 {
		maxSessions = defaultMaxSessions
	}
	for len(s.sessions) >= maxSessions {
		var (
			victim string
			best   uint64
			first  = true
		)
		for id, existing := range s.sessions {
			if first || existing.useSeq < best {
				victim, best, first = id, existing.useSeq, false
			}
		}
		if victim == "" {
			break
		}
		delete(s.sessions, victim)
	}

	var sid string
	for {
		var err error
		sid, err = randomToken(16)
		if err != nil {
			return nil, err
		}
		if _, exists := s.sessions[sid]; !exists {
			break
		}
	}
	sess.id = sid
	s.useSeq++
	sess.lastUsed = now
	sess.useSeq = s.useSeq
	s.sessions[sid] = sess
	return sess, nil
}

func (s *Server) getSession(sid string) *session {
	if sid == "" {
		return nil
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sid]
	if !ok {
		return nil
	}
	if now.Sub(sess.lastUsed) >= s.sessionTTL {
		delete(s.sessions, sid)
		return nil
	}
	s.useSeq++
	sess.lastUsed = now
	sess.useSeq = s.useSeq
	return sess
}

func (s *Server) deleteSession(sid string) bool {
	if sid == "" {
		return false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sid]
	if !ok {
		return false
	}
	delete(s.sessions, sid)
	if now.Sub(sess.lastUsed) >= s.sessionTTL {
		return false
	}
	return true
}

func normalizeRotation(deg int) int {
	r := deg % 360
	if r < 0 {
		r += 360
	}
	return r
}

func modeName(mode sequence.Mode) string {
	if mode == sequence.Random {
		return "random"
	}
	return "normal"
}

func imageCount(n int) string {
	if n == 1 {
		return "1 image"
	}
	return fmt.Sprintf("%d images", n)
}

func sortDisplayName(sortBy string) string {
	switch sortBy {
	case "ctime":
		return "ctime order (newest saved first)"
	case "ctime-oldest":
		return "ctime order (oldest saved first)"
	case "modified":
		return "modified-time order (newest first)"
	case "size":
		return "size order (largest first)"
	case "name":
		return "name order"
	default:
		return "natural order"
	}
}

func isCTimeSort(sortBy string) bool {
	return sortBy == "ctime" || sortBy == "ctime-oldest"
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func entryName(entry scan.Entry) string {
	if entry.Name != "" {
		return entry.Name
	}
	return filepath.Base(entry.Path)
}

func (s *session) scanSortLocked() string {
	if s.currentSort != "" {
		return s.currentSort
	}
	if s.server.cfg.Sort != "" {
		return s.server.cfg.Sort
	}
	return "natural"
}

func (s *session) imageURLLocked(index int) string {
	return fmt.Sprintf("/api/sessions/%s/images/%d/%d", s.id, s.snapshot, index)
}

func (s *session) neighborURLLocked(dir int) *string {
	entry, ok := s.seq.Peek(dir, 1)
	if !ok {
		return nil
	}
	index := -1
	for i := range s.entries {
		if s.entries[i].Path == entry.Path {
			index = i
			break
		}
	}
	if index < 0 {
		return nil
	}
	u := s.imageURLLocked(index)
	return &u
}

func (s *session) stateLocked(toast *toastJSON) stateJSON {
	st := stateJSON{
		Session:    s.id,
		Revision:   s.revision,
		Snapshot:   s.snapshot,
		Folder:     s.folder,
		Order:      orderJSON{Mode: modeName(s.seq.Mode()), Sort: s.scanSortLocked(), Wrap: s.seq.Wrap()},
		Empty:      len(s.entries) == 0,
		AllFailed:  s.allFailed && len(s.entries) > 0,
		FirstError: s.firstFail,
		Settings: settingsJSON{
			FitUpscale:    s.server.cfg.FitUpscale,
			Resample:      s.server.cfg.Resample,
			Background:    s.server.cfg.Background,
			ShowInfo:      s.server.cfg.ShowInfo,
			PrefetchCount: s.server.cfg.PrefetchCount,
		},
		Toast: toast,
	}
	if st.Empty {
		st.AllFailed = false
		st.Current = nil
		return st
	}
	if s.allFailed {
		st.Current = nil
		return st
	}
	entry, ok := s.seq.Current()
	if !ok {
		return st
	}
	index := s.seq.Index()
	if index < 0 || index >= len(s.entries) {
		return st
	}
	meta, ok := s.metas[entry.Path]
	if !ok {
		if m, err := inspectImage(entry.Path, s.server.cfg.MaxImageMegapixels); err == nil {
			meta = m
			s.metas[entry.Path] = m
		}
	}
	cur := &currentJSON{
		Name:      entryName(entry),
		Dir:       filepath.Dir(entry.Path),
		Index:     index + 1,
		Count:     len(s.entries),
		Width:     meta.Width,
		Height:    meta.Height,
		Rotation:  normalizeRotation(s.rotations[entry.Path]),
		Format:    meta.Format,
		SizeBytes: entry.Size,
		MTime:     formatTime(entry.ModTime),
		CTime:     formatTime(entry.CTime),
		ImageURL:  s.imageURLLocked(index),
	}
	cur.PrevURL = s.neighborURLLocked(-1)
	cur.NextURL = s.neighborURLLocked(1)
	st.Current = cur
	return st
}

func (s *session) validateEntryLocked(entry scan.Entry) (imageMeta, string) {
	meta, err := inspectImage(entry.Path, s.server.cfg.MaxImageMegapixels)
	if err != nil {
		return imageMeta{}, friendlyImageError(err, s.server.cfg.MaxImageMegapixels)
	}
	s.metas[entry.Path] = meta
	return meta, ""
}

func (s *session) recordFailureLocked(path, msg string) *toastJSON {
	s.failed[path] = msg
	name := filepath.Base(path)
	if s.firstFail == "" {
		s.firstFail = fmt.Sprintf("%s: %s", name, msg)
	}
	return &toastJSON{Text: fmt.Sprintf("Skipped %s  —  %s", name, msg), Error: true}
}

func (s *session) stepOneLocked(dir int) (scan.Entry, bool) {
	if dir > 0 {
		return s.seq.Next()
	}
	return s.seq.Prev()
}

func (s *session) stepSkippingFailedLocked(dir int) (scan.Entry, bool) {
	n := s.seq.Len()
	for i := 0; i < n; i++ {
		entry, ok := s.stepOneLocked(dir)
		if !ok {
			return scan.Entry{}, false
		}
		if _, bad := s.failed[entry.Path]; !bad {
			return entry, true
		}
	}
	return scan.Entry{}, false
}

// findValidLocked advances through the sequence in dir (then the opposite
// direction) skipping already-failed entries, validating unvalidated ones,
// and stops at the first valid entry. It updates allFailed.
func (s *session) findValidLocked(dir int, lastToast *toastJSON) *toastJSON {
	n := s.seq.Len()
	if n == 0 {
		s.allFailed = false
		return lastToast
	}
	if dir != -1 {
		dir = 1
	}
	try := func(d int) bool {
		for i := 0; i < n; i++ {
			entry, ok := s.stepOneLocked(d)
			if !ok {
				return false
			}
			if _, bad := s.failed[entry.Path]; bad {
				continue
			}
			if _, msg := s.validateEntryLocked(entry); msg != "" {
				lastToast = s.recordFailureLocked(entry.Path, msg)
				continue
			}
			return true
		}
		return false
	}
	if try(dir) || try(-dir) {
		s.allFailed = false
		return lastToast
	}
	s.allFailed = true
	return lastToast
}

// validateCurrentLocked validates the entry currently selected by the
// sequence and auto-skips failures in dir (then the opposite direction).
func (s *session) validateCurrentLocked(dir int) *toastJSON {
	n := s.seq.Len()
	if n == 0 {
		s.allFailed = false
		return nil
	}
	if dir != -1 {
		dir = 1
	}
	entry, ok := s.seq.Current()
	if !ok {
		s.allFailed = true
		return nil
	}
	if reason, bad := s.failed[entry.Path]; bad {
		last := &toastJSON{
			Text:  fmt.Sprintf("Skipped %s  —  %s", filepath.Base(entry.Path), reason),
			Error: true,
		}
		return s.findValidLocked(dir, last)
	}
	if _, msg := s.validateEntryLocked(entry); msg != "" {
		last := s.recordFailureLocked(entry.Path, msg)
		return s.findValidLocked(dir, last)
	}
	s.allFailed = false
	return nil
}

func (s *session) boundaryToast(dir int) *toastJSON {
	if s.seq.Len() <= 1 {
		return nil
	}
	if s.seq.Mode() == sequence.Random {
		if dir > 0 {
			return &toastJSON{Text: "End of shuffle cycle (wrap is off)"}
		}
		return &toastJSON{Text: "Start of shuffle history (wrap is off)"}
	}
	if dir > 0 {
		return &toastJSON{Text: "End of folder (wrap is off)"}
	}
	return &toastJSON{Text: "Start of folder (wrap is off)"}
}

func (s *session) navigate(dir int) *toastJSON {
	n := s.seq.Len()
	if n == 0 || s.allFailed {
		return nil
	}
	if n <= 1 {
		return nil
	}
	if dir != -1 {
		dir = 1
	}
	for i := 0; i < n; i++ {
		entry, ok := s.stepOneLocked(dir)
		if !ok {
			return s.boundaryToast(dir)
		}
		if _, bad := s.failed[entry.Path]; bad {
			continue
		}
		if _, msg := s.validateEntryLocked(entry); msg != "" {
			last := s.recordFailureLocked(entry.Path, msg)
			last = s.findValidLocked(dir, last)
			s.revision++
			return last
		}
		s.allFailed = false
		s.revision++
		return nil
	}
	s.allFailed = true
	s.revision++
	return nil
}

func (s *session) jumpExtreme(first bool) *toastJSON {
	n := s.seq.Len()
	if n == 0 || s.allFailed {
		return nil
	}
	dir := 1
	var ok bool
	if first {
		_, ok = s.seq.First()
	} else {
		_, ok = s.seq.Last()
		dir = -1
	}
	if !ok {
		return nil
	}
	toast := s.validateCurrentLocked(dir)
	s.revision++
	return toast
}

func (s *session) toggleRandom() *toastJSON {
	n := s.seq.Len()
	if n == 0 {
		return nil
	}
	target := sequence.Random
	if s.seq.Mode() == sequence.Random {
		target = sequence.Ordered
	}
	if _, ok := s.seq.SetMode(target); !ok {
		return nil
	}
	s.revision++
	if target == sequence.Random {
		return &toastJSON{Text: fmt.Sprintf("Random mode on  ·  %s", imageCount(n))}
	}
	if idx := s.seq.Index(); idx >= 0 {
		return &toastJSON{Text: fmt.Sprintf("Normal order  ·  %d / %d", idx+1, n)}
	}
	return nil
}

func (s *session) rotate(delta int) *toastJSON {
	if s.seq.Len() == 0 || s.allFailed {
		return nil
	}
	entry, ok := s.seq.Current()
	if !ok {
		return nil
	}
	s.rotations[entry.Path] = normalizeRotation(s.rotations[entry.Path] + delta)
	s.revision++
	switch delta {
	case 90:
		return &toastJSON{Text: "Rotated 90° clockwise"}
	case -90:
		return &toastJSON{Text: "Rotated 90° counter-clockwise"}
	default:
		return &toastJSON{Text: "Rotated 180°"}
	}
}

func (s *session) nextCTimeTargetLocked() string {
	switch s.scanSortLocked() {
	case "ctime":
		return "ctime-oldest"
	case "ctime-oldest":
		base := s.server.cfg.Sort
		if base == "" || isCTimeSort(base) {
			base = "natural"
		}
		return base
	default:
		return "ctime"
	}
}

func (s *session) cycleCTime() *toastJSON {
	if s.seq.Len() == 0 {
		return nil
	}
	target := s.nextCTimeTargetLocked()
	entries, err := s.server.scanFiltered(s.folder, target, s.server.cfg.Recursive, s.server.cfg.IncludeHidden)
	if err != nil {
		return &toastJSON{Text: fmt.Sprintf("Sort change failed  —  %v", err), Error: true}
	}
	wasAllFailed := s.allFailed
	s.currentSort = target
	s.entries = append([]scan.Entry(nil), entries...)
	s.seq.Update(s.entries)
	s.metas = make(map[string]imageMeta)
	s.snapshot++
	s.revision++

	var skipToast *toastJSON
	if len(s.entries) == 0 {
		s.failed = make(map[string]string)
		s.allFailed = false
		s.firstFail = ""
	} else if !wasAllFailed {
		skipToast = s.validateCurrentLocked(1)
	}
	if skipToast != nil {
		return skipToast
	}
	switch target {
	case "ctime":
		return &toastJSON{Text: "ctime order on  ·  newest saved first"}
	case "ctime-oldest":
		return &toastJSON{Text: "ctime order reversed  ·  oldest saved first"}
	default:
		return &toastJSON{Text: "ctime order off  ·  " + sortDisplayName(target)}
	}
}

func (s *session) rescan() *toastJSON {
	entries, err := s.server.scanFiltered(s.folder, s.scanSortLocked(), s.server.cfg.Recursive, s.server.cfg.IncludeHidden)
	if err != nil {
		return &toastJSON{Text: fmt.Sprintf("Rescan failed  —  %v", err), Error: true}
	}
	s.failed = make(map[string]string)
	s.allFailed = false
	s.firstFail = ""
	s.metas = make(map[string]imageMeta)
	s.entries = append([]scan.Entry(nil), entries...)
	s.seq.Update(s.entries)
	s.snapshot++
	s.revision++

	if len(s.entries) == 0 {
		return &toastJSON{Text: "Rescanned  ·  no images found"}
	}
	if skipToast := s.validateCurrentLocked(1); skipToast != nil {
		return skipToast
	}
	return &toastJSON{Text: fmt.Sprintf("Rescanned  ·  %s", imageCount(len(s.entries)))}
}

func (s *session) imageError() *toastJSON {
	if s.seq.Len() == 0 || s.allFailed {
		return nil
	}
	entry, ok := s.seq.Current()
	if !ok {
		return nil
	}
	const msg = "could not decode image (file may be corrupt)"
	last := s.recordFailureLocked(entry.Path, msg)
	last = s.findValidLocked(1, last)
	s.revision++
	return last
}

func (s *session) applyOpenLocked(newFolder string, entries []scan.Entry, selectPath string) *toastJSON {
	mode := s.seq.Mode()
	wrap := s.seq.Wrap()
	s.folder = newFolder
	s.entries = append([]scan.Entry(nil), entries...)
	s.failed = make(map[string]string)
	s.allFailed = false
	s.firstFail = ""
	s.rotations = make(map[string]int)
	s.metas = make(map[string]imageMeta)
	s.seq = sequence.New(s.entries, mode, wrap, s.rng)
	if selectPath != "" {
		s.seq.SelectPath(selectPath)
	}
	s.snapshot++
	s.revision++
	s.server.rememberRecent(newFolder)
	if len(s.entries) == 0 {
		return nil
	}
	if skipToast := s.validateCurrentLocked(1); skipToast != nil {
		return skipToast
	}
	return &toastJSON{Text: fmt.Sprintf("Opened %s  ·  %s", newFolder, imageCount(len(s.entries)))}
}
