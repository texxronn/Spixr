package loader

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"spixr/internal/imaging"
)

func testImage(w, h int, shade uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: shade, G: 40, B: 60, A: 255})
		}
	}
	return img
}

type fakeDecoder struct {
	mu    sync.Mutex
	calls []string
	fn    func(path string) (*image.NRGBA, error)
}

func (f *fakeDecoder) Decode(path string, _ int) (*image.NRGBA, imaging.Info, error) {
	f.mu.Lock()
	f.calls = append(f.calls, path)
	f.mu.Unlock()
	if f.fn != nil {
		img, err := f.fn(path)
		return img, imaging.Info{}, err
	}
	return testImage(4, 4, 1), imaging.Info{}, nil
}

func (f *fakeDecoder) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeDecoder) count(path string) int {
	n := 0
	for _, p := range f.paths() {
		if p == path {
			n++
		}
	}
	return n
}

type fakePreviewer struct {
	mu    sync.Mutex
	edges []int
}

func (p *fakePreviewer) Preview(_ *image.NRGBA, maxEdge int) *image.NRGBA {
	p.mu.Lock()
	p.edges = append(p.edges, maxEdge)
	p.mu.Unlock()
	return testImage(2, 2, 7)
}

func (p *fakePreviewer) seenEdges() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.edges...)
}

func recvResult(t *testing.T, ch <-chan Result) Result {
	t.Helper()
	select {
	case r, ok := <-ch:
		if !ok {
			t.Fatal("results channel closed unexpectedly")
		}
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for loader result")
		return Result{}
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCurrentSuccessCachesPreview(t *testing.T) {
	dec := &fakeDecoder{}
	prev := &fakePreviewer{}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: prev.Preview})
	defer ld.Close()

	gen, cached := ld.RequestCurrent("a.jpg")
	if gen == 0 {
		t.Fatal("generation should be non-zero")
	}
	if cached != nil {
		t.Fatal("unexpected cached preview before first decode")
	}

	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen || res.Path != "a.jpg" {
		t.Fatalf("unexpected result metadata: %+v", res)
	}
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.Full == nil || res.Full.Bounds().Dx() != 4 || res.Full.Bounds().Dy() != 4 {
		t.Fatalf("expected 4x4 full image, got %v", res.Full)
	}
	if res.Preview == nil || res.Preview.Bounds().Dx() != 2 {
		t.Fatalf("expected 2x2 preview, got %v", res.Preview)
	}
	if got := ld.CachedPreview("a.jpg"); got == nil || got.Bounds().Dx() != 2 {
		t.Fatalf("preview was not cached: %v", got)
	}

	// A second request for the same path returns the cached preview immediately.
	gen2, cached := ld.RequestCurrent("a.jpg")
	if gen2 <= gen {
		t.Fatalf("generation should increase: %d -> %d", gen, gen2)
	}
	if cached == nil || cached.Bounds().Dx() != 2 {
		t.Fatalf("expected cached preview immediately, got %v", cached)
	}
	res2 := recvResult(t, ld.Results())
	if res2.Generation != gen2 || !res2.IsCurrent || res2.Err != nil {
		t.Fatalf("unexpected second result: %+v", res2)
	}
}

func TestCurrentErrorNotCached(t *testing.T) {
	boom := errors.New("boom")
	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "bad.jpg" {
			return nil, boom
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	defer ld.Close()

	gen, _ := ld.RequestCurrent("bad.jpg")
	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen || res.Path != "bad.jpg" {
		t.Fatalf("unexpected metadata: %+v", res)
	}
	if !errors.Is(res.Err, boom) {
		t.Fatalf("expected boom, got %v", res.Err)
	}
	if res.Full != nil || res.Preview != nil {
		t.Fatalf("error result should not carry images: %+v", res)
	}
	if got := ld.CachedPreview("bad.jpg"); got != nil {
		t.Fatalf("failed image should not be cached, got %v", got)
	}
}

func TestPrefetchCachesAndNotifies(t *testing.T) {
	dec := &fakeDecoder{}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	defer ld.Close()

	gen, _ := ld.RequestCurrent("cur.jpg")
	cur := recvResult(t, ld.Results())
	if !cur.IsCurrent || cur.Generation != gen {
		t.Fatalf("unexpected current result: %+v", cur)
	}

	ld.Prefetch([]string{"n1.jpg", "n2.jpg", "cur.jpg", "n1.jpg", ""})
	seen := map[string]bool{}
	for len(seen) < 2 {
		res := recvResult(t, ld.Results())
		if res.IsCurrent {
			t.Fatalf("unexpected current result: %+v", res)
		}
		if res.Generation != gen {
			t.Fatalf("unexpected generation: %+v", res)
		}
		if res.Full != nil || res.Err != nil || res.Preview == nil {
			t.Fatalf("unexpected prefetch result shape: %+v", res)
		}
		seen[res.Path] = true
	}
	if !seen["n1.jpg"] || !seen["n2.jpg"] {
		t.Fatalf("expected prefetch results for neighbours, got %v", seen)
	}
	if dec.count("cur.jpg") != 1 {
		t.Fatalf("current image should not be prefetched again: %v", dec.paths())
	}
	if dec.count("n1.jpg") != 1 || dec.count("n2.jpg") != 1 {
		t.Fatalf("duplicate prefetch decode: %v", dec.paths())
	}
	if ld.CachedPreview("n1.jpg") == nil || ld.CachedPreview("n2.jpg") == nil {
		t.Fatal("prefetch previews should be cached")
	}

	// Cached paths are skipped on subsequent prefetch requests.
	ld.Prefetch([]string{"n1.jpg", "n2.jpg", "n3.jpg"})
	res := recvResult(t, ld.Results())
	if res.Path != "n3.jpg" {
		t.Fatalf("expected only n3 prefetched, got %+v", res)
	}
	if dec.count("n1.jpg") != 1 || dec.count("n2.jpg") != 1 || dec.count("n3.jpg") != 1 {
		t.Fatalf("unexpected decode counts: %v", dec.paths())
	}
}

func TestPrefetchBeforeAnyRequestIsIgnored(t *testing.T) {
	dec := &fakeDecoder{}
	ld := New(Options{Workers: 1, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	defer ld.Close()

	ld.Prefetch([]string{"a.jpg"})
	// A subsequent current request should only decode its own path.
	gen, _ := ld.RequestCurrent("cur.jpg")
	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen || res.Path != "cur.jpg" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := dec.paths(); len(got) != 1 || got[0] != "cur.jpg" {
		t.Fatalf("expected only cur.jpg decoded, got %v", got)
	}
}

func TestStaleInFlightCurrentIsDiscarded(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "old.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	gen1, _ := ld.RequestCurrent("old.jpg")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old decode never started")
	}

	gen2, _ := ld.RequestCurrent("new.jpg")
	releaseFn()

	res := recvResult(t, ld.Results())
	if res.Generation != gen2 || res.Path != "new.jpg" || !res.IsCurrent {
		t.Fatalf("expected only new.jpg result (gen %d, old gen %d), got %+v", gen2, gen1, res)
	}
	select {
	case extra := <-ld.Results():
		t.Fatalf("unexpected extra result: %+v", extra)
	case <-time.After(50 * time.Millisecond):
	}
	if ld.CachedPreview("old.jpg") != nil {
		t.Fatal("stale image must not be cached")
	}
	if ld.CachedPreview("new.jpg") == nil {
		t.Fatal("new image preview should be cached")
	}
}

func TestRequestCurrentCancelsPendingPrefetch(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "cur.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	ld.RequestCurrent("cur.jpg")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("current decode never started")
	}
	ld.Prefetch([]string{"never.jpg"})
	gen2, _ := ld.RequestCurrent("b.jpg")
	releaseFn()

	res := recvResult(t, ld.Results())
	if res.Generation != gen2 || res.Path != "b.jpg" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if dec.count("never.jpg") != 0 {
		t.Fatalf("cancelled prefetch was decoded: %v", dec.paths())
	}
}

func TestCurrentPriorityOverQueuedPrefetch(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "blocker.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	ld.RequestCurrent("blocker.jpg")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("blocker decode never started")
	}

	// Both a current job and prefetches are queued for the new generation.
	gen2, _ := ld.RequestCurrent("B.jpg")
	ld.Prefetch([]string{"p1.jpg", "p2.jpg"})
	releaseFn()

	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen2 || res.Path != "B.jpg" {
		t.Fatalf("current job should be delivered first, got %+v", res)
	}
	waitFor(t, "prefetch jobs to finish", func() bool {
		return len(dec.paths()) >= 4 && ld.CachedPreview("p1.jpg") != nil && ld.CachedPreview("p2.jpg") != nil
	})
	want := []string{"blocker.jpg", "B.jpg", "p1.jpg", "p2.jpg"}
	got := dec.paths()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("decode order = %v, want %v", got, want)
	}
	if ld.CachedPreview("blocker.jpg") != nil {
		t.Fatal("stale blocker must not be cached")
	}
}

func TestStaleInFlightPrefetchIsDiscarded(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "p1.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	ld.RequestCurrent("cur.jpg")
	cur := recvResult(t, ld.Results())
	if !cur.IsCurrent {
		t.Fatalf("unexpected result: %+v", cur)
	}

	ld.Prefetch([]string{"p1.jpg"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("prefetch decode never started")
	}
	gen2, _ := ld.RequestCurrent("b.jpg")
	releaseFn()

	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen2 || res.Path != "b.jpg" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if ld.CachedPreview("p1.jpg") != nil {
		t.Fatal("stale prefetch preview must not be cached")
	}
	select {
	case extra := <-ld.Results():
		if extra.Path == "p1.jpg" {
			t.Fatalf("stale prefetch notification delivered: %+v", extra)
		}
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPrefetchSkipsInFlightAndReplacesQueue(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "p1.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	ld.RequestCurrent("cur.jpg")
	if res := recvResult(t, ld.Results()); !res.IsCurrent {
		t.Fatalf("unexpected result: %+v", res)
	}

	ld.Prefetch([]string{"p1.jpg", "p2.jpg"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("p1 decode never started")
	}
	// Replace the queue while p1 is still decoding. p1 is in flight and must
	// not be queued twice; p2 is re-queued and p3 is added.
	ld.Prefetch([]string{"p1.jpg", "p2.jpg", "p3.jpg"})
	releaseFn()

	got := map[string]bool{}
	for len(got) < 3 {
		res := recvResult(t, ld.Results())
		if res.IsCurrent {
			t.Fatalf("unexpected current result: %+v", res)
		}
		got[res.Path] = true
	}
	for _, p := range []string{"p1.jpg", "p2.jpg", "p3.jpg"} {
		if dec.count(p) != 1 {
			t.Fatalf("%s decoded %d times, want 1 (calls: %v)", p, dec.count(p), dec.paths())
		}
	}
}

func TestCancelDiscardsInFlightAndPendingWork(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseFn := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseFn)

	dec := &fakeDecoder{fn: func(path string) (*image.NRGBA, error) {
		if path == "running.jpg" {
			close(started)
			<-release
		}
		return testImage(4, 4, 1), nil
	}}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, Decode: dec.Decode, MakePreview: (&fakePreviewer{}).Preview})
	t.Cleanup(ld.Close)

	gen, _ := ld.RequestCurrent("running.jpg")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("decode never started")
	}
	ld.Prefetch([]string{"queued.jpg"})
	ld.Cancel()
	releaseFn()

	select {
	case res := <-ld.Results():
		t.Fatalf("cancelled generation %d should not deliver a result, got %+v", gen, res)
	case <-time.After(50 * time.Millisecond):
	}
	if dec.count("queued.jpg") != 0 {
		t.Fatalf("queued work ran after Cancel: %v", dec.paths())
	}
	if ld.CachedPreview("running.jpg") != nil {
		t.Fatal("cancelled in-flight image must not be cached")
	}

	// The loader remains usable after Cancel; the next generation starts cleanly.
	gen2, _ := ld.RequestCurrent("fresh.jpg")
	res := recvResult(t, ld.Results())
	if !res.IsCurrent || res.Generation != gen2 || res.Path != "fresh.jpg" || res.Err != nil {
		t.Fatalf("unexpected result after Cancel: %+v", res)
	}
}

func TestCacheLRUAndBudget(t *testing.T) {
	ld := New(Options{Workers: 1, CacheBytes: 192})
	defer ld.Close()

	put := func(path string, w, h int) {
		ld.mu.Lock()
		defer ld.mu.Unlock()
		ld.cachePutLocked(path, testImage(w, h, 1))
	}
	get := func(path string) bool { return ld.CachedPreview(path) != nil }

	put("a", 4, 4) // 64 bytes
	put("b", 4, 4) // 64
	put("c", 4, 4) // 64 -> total 192
	if !get("a") || !get("b") || !get("c") {
		t.Fatal("all three entries should fit")
	}

	// Adding d evicts a (least recently used after a,b,c were touched in order).
	put("d", 4, 4)
	if get("a") {
		t.Fatal("a should have been evicted")
	}
	if !get("b") || !get("c") || !get("d") {
		t.Fatal("b, c, d should remain cached")
	}

	// Touch b so that c becomes the least recently used.
	if !get("b") {
		t.Fatal("b missing")
	}
	put("e", 4, 4)
	if get("c") {
		t.Fatal("c should have been evicted after b was touched")
	}
	if !get("b") || !get("d") || !get("e") {
		t.Fatal("b, d, e should remain cached")
	}

	// Replacing an existing entry updates its size and keeps the budget honest.
	ld.mu.Lock()
	ld.cachePutLocked("b", testImage(4, 4, 2))
	ld.mu.Unlock()
	if !get("b") {
		t.Fatal("b missing after replacement")
	}

	// The limit counts all entries and never goes negative.
	ld.mu.Lock()
	used, limit := ld.cacheUsed, ld.cacheBytes
	ld.mu.Unlock()
	if used > limit {
		t.Fatalf("cacheUsed = %d exceeds limit %d", used, limit)
	}

	// Shrinking the budget evicts immediately.
	ld.SetCacheBytes(128)
	ld.mu.Lock()
	used, limit = ld.cacheUsed, ld.cacheBytes
	entries := len(ld.cache)
	ld.mu.Unlock()
	if used > limit || entries > 2 {
		t.Fatalf("after shrink: used=%d limit=%d entries=%d", used, limit, entries)
	}

	// An entry larger than the whole budget is not stored, and an existing
	// entry for the same path is removed.
	put("huge", 100, 100)
	if get("huge") {
		t.Fatal("oversized entry should not be cached")
	}
	ld.mu.Lock()
	ld.cachePutLocked("tiny", testImage(2, 2, 1))
	ld.cacheBytes = 8 // smaller than tiny (16 bytes)
	ld.cachePutLocked("tiny", testImage(2, 2, 1))
	_, tinyCached := ld.cache["tiny"]
	ld.mu.Unlock()
	if tinyCached {
		t.Fatal("oversized replacement should remove the entry")
	}
}

func TestClearCacheAndSettings(t *testing.T) {
	prev := &fakePreviewer{}
	ld := New(Options{Workers: 1, CacheBytes: 1 << 20, PreviewEdge: 1024, MaxMegapixels: 12, Decode: (&fakeDecoder{}).Decode, MakePreview: prev.Preview})
	defer ld.Close()

	ld.RequestCurrent("a.jpg")
	_ = recvResult(t, ld.Results())
	if ld.CachedPreview("a.jpg") == nil {
		t.Fatal("expected cached preview")
	}
	ld.ClearCache()
	if ld.CachedPreview("a.jpg") != nil {
		t.Fatal("cache should be empty after ClearCache")
	}

	ld.SetPreviewEdge(100) // clamped to 256
	ld.RequestCurrent("b.jpg")
	_ = recvResult(t, ld.Results())
	ld.SetPreviewEdge(4096)
	ld.RequestCurrent("c.jpg")
	_ = recvResult(t, ld.Results())

	edges := prev.seenEdges()
	if len(edges) != 3 || edges[0] != 1024 || edges[1] != 256 || edges[2] != 4096 {
		t.Fatalf("preview edges = %v, want [1024 256 4096]", edges)
	}

	ld.SetMaxMegapixels(-5)
	ld.mu.Lock()
	if ld.maxMegapixels != 0 {
		t.Fatalf("negative max megapixels should normalize to 0, got %d", ld.maxMegapixels)
	}
	ld.mu.Unlock()

	ld.SetCacheBytes(0)
	ld.mu.Lock()
	if ld.cacheBytes != defaultCacheBytes {
		t.Fatalf("cacheBytes = %d, want default %d", ld.cacheBytes, defaultCacheBytes)
	}
	ld.mu.Unlock()
}

func TestDefaultsAndPreviewEdgeClamp(t *testing.T) {
	ld := New(Options{PreviewEdge: 10, CacheBytes: -1, Workers: 0})
	defer ld.Close()
	ld.mu.Lock()
	defer ld.mu.Unlock()
	if ld.workers != defaultWorkers || ld.cacheBytes != defaultCacheBytes || ld.previewEdge != minPreviewEdge {
		t.Fatalf("unexpected defaults: workers=%d cache=%d edge=%d", ld.workers, ld.cacheBytes, ld.previewEdge)
	}
	if ld.decode == nil || ld.preview == nil {
		t.Fatal("default decode/preview functions should be set")
	}
}

func TestCloseIsIdempotentAndClosesResults(t *testing.T) {
	dec := &fakeDecoder{}
	prev := &fakePreviewer{}
	ld := New(Options{Workers: 2, Decode: dec.Decode, MakePreview: prev.Preview})

	ld.Close()
	ld.Close()

	done := make(chan struct{})
	go func() {
		for range ld.Results() {
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Results channel was not closed by Close")
	}

	// Calls after Close must be safe no-ops.
	if gen, cached := ld.RequestCurrent("x.jpg"); cached != nil || gen != 0 {
		t.Fatalf("RequestCurrent after Close = (%d, %v), want (0, nil)", gen, cached)
	}
	ld.Prefetch([]string{"y.jpg"})
	if ld.CachedPreview("x.jpg") != nil {
		t.Fatal("unexpected cached preview after Close")
	}
	ld.ClearCache()
	ld.SetCacheBytes(1)
	ld.SetPreviewEdge(512)
	ld.SetMaxMegapixels(4)
	if len(dec.paths()) != 0 {
		t.Fatalf("decoder should not have been called after Close: %v", dec.paths())
	}
}
