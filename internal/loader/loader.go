// Package loader implements Spixr's background decode and prefetch pipeline.
//
// A Loader decodes one "current" image at a time into a full-resolution image
// and caches screen-sized previews of it and of prefetched neighbours in a
// bounded LRU cache. Requests carry a generation number so results from stale
// requests are discarded when the user navigates quickly.
package loader

import (
	"container/list"
	"image"
	"sync"

	"spixr/internal/imaging"
)

const (
	defaultWorkers     = 1
	defaultCacheBytes  = 64 << 20
	defaultPreviewEdge = 2560
	minPreviewEdge     = 256
	resultsBuffer      = 64
)

// Result is a completion notification from a Loader.
type Result struct {
	Generation uint64
	Path       string
	// Full is the full-resolution, auto-oriented image. It is non-nil only for
	// successful current jobs.
	Full *image.NRGBA
	// Preview is a screen-sized preview on success and is also present in the
	// preview cache. It is nil on error.
	Preview *image.NRGBA
	// Err is non-nil only for failed current jobs.
	Err error
	// IsCurrent distinguishes full current-image results from prefetch
	// completions.
	IsCurrent bool
}

// Decoder decodes an image file subject to a megapixel limit. It matches
// imaging.Decode.
type Decoder func(path string, maxMegapixels int) (*image.NRGBA, imaging.Info, error)

// Previewer scales an image down to a preview whose longest edge is at most
// maxEdge. It matches imaging.Preview.
type Previewer func(src *image.NRGBA, maxEdge int) *image.NRGBA

// Options configures a Loader. Zero values select sensible defaults.
type Options struct {
	Workers       int       // worker goroutines; default 1, minimum 1
	CacheBytes    int64     // preview-cache budget in bytes; <=0 => 64 MiB
	MaxMegapixels int       // decode limit; <=0 => unlimited
	PreviewEdge   int       // longest preview edge; default 2560, minimum 256
	Decode        Decoder   // optional injection for tests; nil => imaging.Decode
	MakePreview   Previewer // optional injection for tests; nil => imaging.Preview
}

type jobKind uint8

const (
	jobCurrent jobKind = iota
	jobPrefetch
)

type job struct {
	generation    uint64
	path          string
	kind          jobKind
	maxMegapixels int
	previewEdge   int
}

type cacheEntry struct {
	path string
	img  *image.NRGBA
	size int64
}

// Loader schedules decodes on a small worker pool and owns a bounded preview
// cache. All methods are safe for concurrent use.
type Loader struct {
	decode  Decoder
	preview Previewer

	mu         sync.Mutex
	cond       *sync.Cond
	closed     bool
	generation uint64

	// Scheduling state, guarded by mu.
	current        *job
	prefetchQueue  []job
	activeCurrent  map[uint64]string         // generation -> in-flight current path
	activePrefetch map[uint64]map[string]int // generation -> in-flight prefetch path counts

	// Configuration, guarded by mu.
	previewEdge   int
	maxMegapixels int
	cacheBytes    int64

	// Preview LRU, guarded by mu.
	cache     map[string]*list.Element
	lru       *list.List
	cacheUsed int64

	workers int
	wg      sync.WaitGroup

	results   chan Result
	done      chan struct{}
	closeOnce sync.Once
}

// New starts a Loader with the given options.
func New(opts Options) *Loader {
	workers := opts.Workers
	if workers < 1 {
		workers = defaultWorkers
	}
	cacheBytes := opts.CacheBytes
	if cacheBytes <= 0 {
		cacheBytes = defaultCacheBytes
	}
	previewEdge := opts.PreviewEdge
	if previewEdge <= 0 {
		previewEdge = defaultPreviewEdge
	} else if previewEdge < minPreviewEdge {
		previewEdge = minPreviewEdge
	}
	maxMegapixels := opts.MaxMegapixels
	if maxMegapixels < 0 {
		maxMegapixels = 0
	}
	decode := opts.Decode
	if decode == nil {
		decode = imaging.Decode
	}
	preview := opts.MakePreview
	if preview == nil {
		preview = imaging.Preview
	}

	l := &Loader{
		decode:         decode,
		preview:        preview,
		previewEdge:    previewEdge,
		maxMegapixels:  maxMegapixels,
		cacheBytes:     cacheBytes,
		cache:          make(map[string]*list.Element),
		lru:            list.New(),
		activeCurrent:  make(map[uint64]string),
		activePrefetch: make(map[uint64]map[string]int),
		workers:        workers,
		results:        make(chan Result, resultsBuffer),
		done:           make(chan struct{}),
	}
	l.cond = sync.NewCond(&l.mu)
	l.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go l.worker()
	}
	return l
}

// Results returns the channel of completion notifications. It is closed after
// Close has stopped all workers.
func (l *Loader) Results() <-chan Result {
	return l.results
}

// RequestCurrent makes path the sole current image: older queued work is
// discarded, the full image is decoded with high priority, and a preview is
// cached. It returns the new generation token and any cached preview for path
// (without removing it from the cache) so the caller can paint something
// immediately while the full decode runs.
func (l *Loader) RequestCurrent(path string) (uint64, *image.NRGBA) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return l.generation, nil
	}
	l.generation++
	gen := l.generation
	l.current = &job{
		generation:    gen,
		path:          path,
		kind:          jobCurrent,
		maxMegapixels: l.maxMegapixels,
		previewEdge:   l.previewEdge,
	}
	// Pending prefetches belonged to the previous current image.
	l.prefetchQueue = nil
	preview := l.cacheGetLocked(path, true)
	l.cond.Broadcast()
	return gen, preview
}

// Prefetch replaces the queued low-priority preview jobs for the current
// generation with paths, preserving order. Duplicates, the current image,
// already-cached previews and work already pending or in flight are skipped.
func (l *Loader) Prefetch(paths []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.generation == 0 {
		return
	}
	gen := l.generation
	currentPath := ""
	if l.current != nil && l.current.generation == gen {
		currentPath = l.current.path
	}
	if p, ok := l.activeCurrent[gen]; ok {
		currentPath = p
	}
	active := l.activePrefetch[gen]

	queue := make([]job, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if path == "" || seen[path] || path == currentPath {
			continue
		}
		if _, ok := l.cache[path]; ok {
			continue
		}
		if active != nil && active[path] > 0 {
			continue
		}
		seen[path] = true
		queue = append(queue, job{
			generation:    gen,
			path:          path,
			kind:          jobPrefetch,
			maxMegapixels: l.maxMegapixels,
			previewEdge:   l.previewEdge,
		})
	}
	l.prefetchQueue = queue
	if len(queue) > 0 {
		l.cond.Broadcast()
	}
}

// Cancel discards queued work and invalidates in-flight jobs without starting
// new work. Results from jobs that were already running are dropped. The
// preview cache is left untouched. It is a no-op after Close.
func (l *Loader) Cancel() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.generation++
	l.current = nil
	l.prefetchQueue = nil
}

// CachedPreview returns the cached preview for path, if any, and marks it as
// recently used.
func (l *Loader) CachedPreview(path string) *image.NRGBA {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cacheGetLocked(path, true)
}

// SetPreviewEdge changes the longest edge of previews generated by future
// jobs. Values below 256 are clamped to 256. Existing cached previews are
// kept.
func (l *Loader) SetPreviewEdge(px int) {
	if px < minPreviewEdge {
		px = minPreviewEdge
	}
	l.mu.Lock()
	l.previewEdge = px
	l.mu.Unlock()
}

// SetCacheBytes updates the preview-cache budget and evicts entries if needed.
// Values <= 0 restore the 64 MiB default.
func (l *Loader) SetCacheBytes(n int64) {
	if n <= 0 {
		n = defaultCacheBytes
	}
	l.mu.Lock()
	l.cacheBytes = n
	l.evictLocked()
	l.mu.Unlock()
}

// SetMaxMegapixels updates the decode limit for future jobs. Values <= 0 mean
// unlimited.
func (l *Loader) SetMaxMegapixels(n int) {
	if n < 0 {
		n = 0
	}
	l.mu.Lock()
	l.maxMegapixels = n
	l.mu.Unlock()
}

// ClearCache removes every cached preview.
func (l *Loader) ClearCache() {
	l.mu.Lock()
	l.cache = make(map[string]*list.Element)
	l.lru.Init()
	l.cacheUsed = 0
	l.mu.Unlock()
}

// Close stops the workers, discards pending jobs and closes Results. It is
// idempotent and safe to call more than once.
func (l *Loader) Close() {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.closed = true
		l.current = nil
		l.prefetchQueue = nil
		close(l.done)
		l.cond.Broadcast()
		l.mu.Unlock()

		l.wg.Wait()
		close(l.results)
	})
}

func (l *Loader) worker() {
	defer l.wg.Done()
	for {
		l.mu.Lock()
		for !l.closed && l.current == nil && len(l.prefetchQueue) == 0 {
			l.cond.Wait()
		}
		if l.closed {
			l.mu.Unlock()
			return
		}

		var j job
		if l.current != nil {
			j = *l.current
			l.current = nil
			l.activeCurrent[j.generation] = j.path
		} else {
			j = l.prefetchQueue[0]
			l.prefetchQueue[0] = job{}
			l.prefetchQueue = l.prefetchQueue[1:]
			if len(l.prefetchQueue) == 0 {
				l.prefetchQueue = nil
			}
			m := l.activePrefetch[j.generation]
			if m == nil {
				m = make(map[string]int)
				l.activePrefetch[j.generation] = m
			}
			m[j.path]++
		}
		l.mu.Unlock()

		l.run(j)
	}
}

func (l *Loader) run(j job) {
	img, _, err := l.decode(j.path, j.maxMegapixels)

	var preview *image.NRGBA
	if err == nil && img != nil && l.preview != nil {
		preview = l.preview(img, j.previewEdge)
	}

	var (
		res    Result
		notify bool
	)

	l.mu.Lock()
	l.finishActiveLocked(j)

	if !l.closed && j.generation == l.generation {
		switch j.kind {
		case jobCurrent:
			notify = true
			res = Result{
				Generation: j.generation,
				Path:       j.path,
				Err:        err,
				IsCurrent:  true,
			}
			if err == nil {
				res.Full = img
				res.Preview = preview
				if preview != nil {
					l.cachePutLocked(j.path, preview)
				}
			}
		case jobPrefetch:
			if err == nil && preview != nil {
				l.cachePutLocked(j.path, preview)
				notify = true
				res = Result{
					Generation: j.generation,
					Path:       j.path,
					Preview:    preview,
					IsCurrent:  false,
				}
			}
		}
	}
	l.mu.Unlock()

	if !notify {
		return
	}

	if res.IsCurrent {
		// Current results must reach the caller unless the loader is closing.
		select {
		case l.results <- res:
		case <-l.done:
		}
		return
	}

	// Prefetch completions are advisory; never block a worker on a full channel.
	select {
	case <-l.done:
		return
	default:
	}
	select {
	case l.results <- res:
	default:
	}
}

func (l *Loader) finishActiveLocked(j job) {
	switch j.kind {
	case jobCurrent:
		if p, ok := l.activeCurrent[j.generation]; ok && p == j.path {
			delete(l.activeCurrent, j.generation)
		}
	case jobPrefetch:
		m := l.activePrefetch[j.generation]
		if m == nil {
			return
		}
		if m[j.path] > 1 {
			m[j.path]--
		} else {
			delete(m, j.path)
		}
		if len(m) == 0 {
			delete(l.activePrefetch, j.generation)
		}
	}
}

// cacheGetLocked looks up a cached preview. When touch is true it becomes the
// most recently used entry.
func (l *Loader) cacheGetLocked(path string, touch bool) *image.NRGBA {
	el, ok := l.cache[path]
	if !ok {
		return nil
	}
	if touch {
		l.lru.MoveToFront(el)
	}
	return el.Value.(*cacheEntry).img
}

func (l *Loader) cachePutLocked(path string, img *image.NRGBA) {
	if img == nil {
		return
	}
	size := previewSize(img)
	if size <= 0 || size > l.cacheBytes {
		// A single entry larger than the whole budget is not useful.
		if el, ok := l.cache[path]; ok {
			l.removeElementLocked(el)
		}
		return
	}
	if el, ok := l.cache[path]; ok {
		ent := el.Value.(*cacheEntry)
		l.cacheUsed -= ent.size
		ent.img = img
		ent.size = size
		l.cacheUsed += size
		l.lru.MoveToFront(el)
	} else {
		ent := &cacheEntry{path: path, img: img, size: size}
		el := l.lru.PushFront(ent)
		l.cache[path] = el
		l.cacheUsed += size
	}
	l.evictLocked()
}

func (l *Loader) removeElementLocked(el *list.Element) {
	ent := el.Value.(*cacheEntry)
	l.lru.Remove(el)
	delete(l.cache, ent.path)
	l.cacheUsed -= ent.size
	if l.cacheUsed < 0 {
		l.cacheUsed = 0
	}
}

func (l *Loader) evictLocked() {
	for l.cacheUsed > l.cacheBytes {
		el := l.lru.Back()
		if el == nil {
			break
		}
		l.removeElementLocked(el)
	}
}

func previewSize(img *image.NRGBA) int64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	return int64(w) * int64(h) * 4
}
