package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"spixr/internal/config"
	"spixr/internal/scan"
)

func TestSessionCreateStateAndNavigation(t *testing.T) {
	root := t.TempDir()
	pngData := writePNG(t, filepath.Join(root, "01.png"), 4, 3)
	time.Sleep(2 * time.Millisecond)
	jpegData := writeJPEG(t, filepath.Join(root, "02.jpg"), 5, 4)
	time.Sleep(2 * time.Millisecond)
	writePNG(t, filepath.Join(root, "03.png"), 6, 2)

	s := newTestServer(t, root, nil, nil, "")
	h := s.Handler()
	cookie := authCookie(t, s)
	st := createSession(t, h, cookie)

	if st.Session == "" {
		t.Fatal("session id empty")
	}
	if st.Revision != 1 || st.Snapshot != 1 {
		t.Fatalf("revision/snapshot = %d/%d, want 1/1", st.Revision, st.Snapshot)
	}
	if st.Folder != filepath.Clean(root) {
		t.Errorf("folder = %q, want %q", st.Folder, root)
	}
	if st.Current == nil {
		t.Fatal("current is nil")
	}
	c := st.Current
	if c.Name != "01.png" || c.Dir != filepath.Clean(root) || c.Index != 1 || c.Count != 3 {
		t.Errorf("current header = %+v", c)
	}
	if c.Width != 4 || c.Height != 3 || c.Rotation != 0 || c.Format != "png" {
		t.Errorf("current image meta = %+v", c)
	}
	if c.SizeBytes != int64(len(pngData)) {
		t.Errorf("size_bytes = %d, want %d", c.SizeBytes, len(pngData))
	}
	if _, err := time.Parse(time.RFC3339, c.MTime); err != nil {
		t.Errorf("mtime %q not RFC3339: %v", c.MTime, err)
	}
	if _, err := time.Parse(time.RFC3339, c.CTime); err != nil {
		t.Errorf("ctime %q not RFC3339: %v", c.CTime, err)
	}
	wantImage0 := fmt.Sprintf("/api/sessions/%s/images/1/0", st.Session)
	if c.ImageURL != wantImage0 {
		t.Errorf("image_url = %q, want %q", c.ImageURL, wantImage0)
	}
	wantPrev := fmt.Sprintf("/api/sessions/%s/images/1/2", st.Session)
	wantNext := fmt.Sprintf("/api/sessions/%s/images/1/1", st.Session)
	if c.PrevURL == nil || *c.PrevURL != wantPrev {
		t.Errorf("prev_url = %v, want %q", c.PrevURL, wantPrev)
	}
	if c.NextURL == nil || *c.NextURL != wantNext {
		t.Errorf("next_url = %v, want %q", c.NextURL, wantNext)
	}
	if st.Order != (orderJSON{Mode: "normal", Sort: "natural", Wrap: true}) {
		t.Errorf("order = %+v", st.Order)
	}
	if st.Empty || st.AllFailed || st.FirstError != "" {
		t.Errorf("flags = empty:%v all_failed:%v first_error:%q", st.Empty, st.AllFailed, st.FirstError)
	}
	wantSettings := settingsJSON{FitUpscale: false, Resample: "auto", Background: "#12141a", ShowInfo: false, PrefetchCount: 1}
	if st.Settings != wantSettings {
		t.Errorf("settings = %+v, want %+v", st.Settings, wantSettings)
	}
	if st.Toast != nil {
		t.Errorf("create toast = %+v, want nil", st.Toast)
	}

	// GET state returns toast null and same revision.
	code, gst, raw := getState(t, h, st.Session, cookie)
	if code != http.StatusOK {
		t.Fatalf("GET state = %d body=%s", code, raw)
	}
	if gst.Toast != nil || gst.Revision != 1 || gst.Snapshot != 1 || gst.Session != st.Session {
		t.Errorf("GET state mismatch: %+v", gst)
	}

	// Image serving: bytes, headers, ETag/304, range, HEAD, errors.
	rec := imageReq(t, h, http.MethodGet, c.ImageURL, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET image = %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), pngData) {
		t.Errorf("image bytes differ from file")
	}
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("image content-type = %q", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Cache-Control") != "private, max-age=3600" {
		t.Errorf("image cache-control = %q", rec.Header().Get("Cache-Control"))
	}
	authHeaderCheck(t, rec)
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Errorf("missing ETag")
	}
	// If-None-Match -> 304.
	rec304 := imageReq(t, h, http.MethodGet, c.ImageURL, cookie, map[string]string{"If-None-Match": etag})
	if rec304.Code != http.StatusNotModified {
		t.Errorf("conditional GET = %d, want 304", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Errorf("304 body length = %d", rec304.Body.Len())
	}
	// Range -> 206.
	recRange := imageReq(t, h, http.MethodGet, c.ImageURL, cookie, map[string]string{"Range": "bytes=0-9"})
	if recRange.Code != http.StatusPartialContent {
		t.Errorf("range GET = %d, want 206", recRange.Code)
	}
	if !bytes.Equal(recRange.Body.Bytes(), pngData[:10]) {
		t.Errorf("range bytes = %x, want %x", recRange.Body.Bytes(), pngData[:10])
	}
	// HEAD -> headers only.
	recHead := imageReq(t, h, http.MethodHead, c.ImageURL, cookie, nil)
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Errorf("HEAD image status=%d len=%d", recHead.Code, recHead.Body.Len())
	}
	if got := recHead.Header().Get("Content-Length"); got != fmt.Sprintf("%d", len(pngData)) {
		t.Errorf("HEAD content-length = %q, want %d", got, len(pngData))
	}
	// Invalid image URLs.
	for _, target := range []string{
		fmt.Sprintf("/api/sessions/%s/images/2/0", st.Session),
		fmt.Sprintf("/api/sessions/%s/images/1/3", st.Session),
		fmt.Sprintf("/api/sessions/%s/images/1/-1", st.Session),
		fmt.Sprintf("/api/sessions/%s/images/x/0", st.Session),
		fmt.Sprintf("/api/sessions/%s/images/1/x", st.Session),
	} {
		rec = imageReq(t, h, http.MethodGet, target, cookie, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", target, rec.Code)
		}
	}
	rec = imageReq(t, h, http.MethodGet, c.ImageURL, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauth image = %d, want 401", rec.Code)
	}

	// Navigation: next/prev/first/last.
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, cookie)
	if st.Current == nil || st.Current.Name != "02.jpg" || st.Current.Index != 2 || st.Current.Count != 3 || st.Current.Format != "jpeg" || st.Current.Width != 5 || st.Current.Height != 4 {
		t.Fatalf("after next: %+v", st.Current)
	}
	if st.Revision != 2 || st.Snapshot != 1 || st.Toast != nil {
		t.Errorf("after next rev/snap/toast = %d/%d/%+v", st.Revision, st.Snapshot, st.Toast)
	}
	if st.Current.PrevURL == nil || *st.Current.PrevURL != wantImage0 {
		t.Errorf("after next prev_url = %v", st.Current.PrevURL)
	}
	wantImage2 := fmt.Sprintf("/api/sessions/%s/images/1/2", st.Session)
	if st.Current.NextURL == nil || *st.Current.NextURL != wantImage2 {
		t.Errorf("after next next_url = %v", st.Current.NextURL)
	}
	// Old snapshot URLs remain fetchable.
	rec = imageReq(t, h, http.MethodGet, wantImage0, cookie, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngData) {
		t.Errorf("old URL after navigation = %d", rec.Code)
	}
	// New current image is JPEG.
	rec = imageReq(t, h, http.MethodGet, st.Current.ImageURL, cookie, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(rec.Body.Bytes(), jpegData) {
		t.Errorf("jpeg image response = %d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, cookie)
	if st.Current == nil || st.Current.Name != "01.png" || st.Revision != 3 || st.Toast != nil {
		t.Errorf("after prev: %+v", st)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "first"}, cookie)
	if st.Current == nil || st.Current.Name != "01.png" || st.Toast != nil {
		t.Errorf("after first: %+v", st)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "last"}, cookie)
	if st.Current == nil || st.Current.Name != "03.png" || st.Current.Index != 3 || st.Toast != nil {
		t.Errorf("after last: %+v", st)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, cookie)
	if st.Current == nil || st.Current.Name != "01.png" || st.Current.Index != 1 || st.Toast != nil {
		t.Fatalf("after wrapping next: %+v", st.Current)
	}

	// Independent session starts at the startup snapshot.
	st2 := createSession(t, h, cookie)
	if st2.Session == st.Session || st2.Current == nil || st2.Current.Name != "01.png" {
		t.Fatalf("second session = %+v", st2)
	}
	st2 = mustAct(t, h, st2.Session, map[string]any{"action": "next"}, cookie)
	if st2.Current == nil || st2.Current.Name != "02.jpg" {
		t.Fatalf("second session next = %+v", st2.Current)
	}
	_, s1After, _ := getState(t, h, st.Session, cookie)
	if s1After.Current == nil || s1After.Current.Name != "01.png" {
		t.Errorf("session 1 affected by session 2: %+v", s1After.Current)
	}

	// Missing session and invalid action.
	code, _, raw = getState(t, h, "missing-session", cookie)
	if code != http.StatusNotFound || !strings.Contains(raw, "session not found") {
		t.Errorf("missing session = %d %q", code, raw)
	}
	code, _, raw = act(t, h, st.Session, map[string]any{"action": "bogus"}, cookie)
	if code != http.StatusBadRequest {
		t.Errorf("invalid action status = %d body=%s", code, raw)
	}
	var er errorResponse
	if err := json.Unmarshal([]byte(raw), &er); err != nil || er.Error == "" {
		t.Errorf("invalid action body = %q", raw)
	}

	// DELETE session.
	rec = doReq(t, h, httptest.NewRequest(http.MethodDelete, "/api/sessions/"+st.Session, nil), cookie)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE session = %d body=%s", rec.Code, rec.Body.String())
	}
	code, _, _ = getState(t, h, st.Session, cookie)
	if code != http.StatusNotFound {
		t.Errorf("GET deleted session = %d, want 404", code)
	}
	rec = imageReq(t, h, http.MethodGet, wantImage0, cookie, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("image of deleted session = %d, want 404", rec.Code)
	}
	rec = doReq(t, h, httptest.NewRequest(http.MethodDelete, "/api/sessions/"+st.Session, nil), cookie)
	if rec.Code != http.StatusNotFound {
		t.Errorf("DELETE missing session = %d, want 404", rec.Code)
	}
}

func TestWrapOffBoundariesAndSingleImage(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	writePNG(t, filepath.Join(root, "02.png"), 2, 2)
	writePNG(t, filepath.Join(root, "03.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open"; cfg.Wrap = false }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Current == nil || st.Current.Name != "01.png" || st.Order.Wrap {
		t.Fatalf("initial = %+v order=%+v", st.Current, st.Order)
	}
	// prev at start boundary.
	st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, nil)
	if st.Current == nil || st.Current.Name != "01.png" {
		t.Errorf("prev at boundary moved: %+v", st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Start of folder (wrap is off)" || st.Toast.Error {
		t.Errorf("start boundary toast = %+v", st.Toast)
	}
	if st.Revision != 1 {
		t.Errorf("boundary changed revision to %d", st.Revision)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current.Name != "02.png" || st.Toast != nil {
		t.Errorf("next = %+v toast=%+v", st.Current, st.Toast)
	}
	if st.Current.PrevURL == nil || st.Current.NextURL == nil {
		t.Errorf("middle prev/next urls = %v/%v", st.Current.PrevURL, st.Current.NextURL)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current.Name != "03.png" {
		t.Fatalf("next to last = %+v", st.Current)
	}
	if st.Current.NextURL != nil {
		t.Errorf("last next_url = %v, want nil", *st.Current.NextURL)
	}
	if st.Current.PrevURL == nil {
		t.Errorf("last prev_url nil")
	}
	revBefore := st.Revision
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current.Name != "03.png" || st.Toast == nil || st.Toast.Text != "End of folder (wrap is off)" || st.Toast.Error || st.Revision != revBefore {
		t.Errorf("end boundary = %+v toast=%+v rev=%d", st.Current, st.Toast, st.Revision)
	}

	// Single image navigation is a no-op with no toast.
	singleRoot := t.TempDir()
	writePNG(t, filepath.Join(singleRoot, "only.png"), 2, 2)
	single := newTestServer(t, singleRoot, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	sh := single.Handler()
	st = createSession(t, sh, nil)
	for _, action := range []string{"next", "prev"} {
		st = mustAct(t, sh, st.Session, map[string]any{"action": action}, nil)
		if st.Current == nil || st.Current.Name != "only.png" || st.Toast != nil || st.Revision != 1 {
			t.Errorf("single %s = current %+v toast %+v rev %d", action, st.Current, st.Toast, st.Revision)
		}
	}
	if st.Current.PrevURL != nil || st.Current.NextURL != nil {
		t.Errorf("single prev/next urls = %v/%v", st.Current.PrevURL, st.Current.NextURL)
	}
}

func TestRandomCTimeAndRotate(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	time.Sleep(15 * time.Millisecond)
	writePNG(t, filepath.Join(root, "02.png"), 3, 2)
	time.Sleep(15 * time.Millisecond)
	writePNG(t, filepath.Join(root, "03.png"), 4, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Current == nil || st.Current.Name != "01.png" || st.Revision != 1 || st.Snapshot != 1 {
		t.Fatalf("initial = %+v", st)
	}

	// Rotate before ctime to verify rotation is preserved across sort changes.
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": 90}, nil)
	if st.Current.Rotation != 90 || st.Toast == nil || st.Toast.Text != "Rotated 90° clockwise" || st.Toast.Error {
		t.Fatalf("rotate 90 = rot %d toast %+v", st.Current.Rotation, st.Toast)
	}
	if st.Current.Name != "01.png" || st.Snapshot != 1 {
		t.Errorf("rotate changed current/snapshot: %+v snap=%d", st.Current, st.Snapshot)
	}
	for _, delta := range []int{0, 45, 270, -360} {
		code, _, raw := act(t, h, st.Session, map[string]any{"action": "rotate", "delta": delta}, nil)
		if code != http.StatusBadRequest {
			t.Errorf("rotate delta %d status = %d body=%s", delta, code, raw)
		}
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": 90}, nil)
	if st.Current.Rotation != 180 || st.Toast.Text != "Rotated 90° clockwise" {
		t.Errorf("rotate 90 again = %+v %+v", st.Current, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": -90}, nil)
	if st.Current.Rotation != 90 || st.Toast.Text != "Rotated 90° counter-clockwise" {
		t.Errorf("rotate -90 = %+v %+v", st.Current, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": 180}, nil)
	if st.Current.Rotation != 270 || st.Toast.Text != "Rotated 180°" {
		t.Errorf("rotate 180 = %+v %+v", st.Current, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": -180}, nil)
	if st.Current.Rotation != 90 || st.Toast.Text != "Rotated 180°" {
		t.Errorf("rotate -180 = %+v %+v", st.Current, st.Toast)
	}
	// Rotation remembered per path within the session.
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current.Name != "02.png" || st.Current.Rotation != 0 {
		t.Errorf("next after rotate = %+v", st.Current)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, nil)
	if st.Current.Name != "01.png" || st.Current.Rotation != 90 {
		t.Errorf("return to rotated image = %+v", st.Current)
	}
	revBefore := st.Revision
	snapBefore := st.Snapshot

	// ctime cycle: natural -> ctime -> ctime-oldest -> natural.
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "ctime" {
		t.Fatalf("ctime sort = %q", st.Order.Sort)
	}
	if st.Toast == nil || st.Toast.Text != "ctime order on  ·  newest saved first" || st.Toast.Error {
		t.Errorf("ctime toast = %+v", st.Toast)
	}
	if st.Snapshot != snapBefore+1 {
		t.Errorf("ctime snapshot = %d, want %d", st.Snapshot, snapBefore+1)
	}
	if st.Current == nil || st.Current.Name != "01.png" {
		t.Errorf("ctime did not preserve current: %+v", st.Current)
	} else if st.Current.Index != 3 {
		t.Errorf("ctime newest-first index of oldest 01.png = %d, want 3", st.Current.Index)
	}
	if st.Revision <= revBefore {
		t.Errorf("ctime revision did not advance")
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "ctime-oldest" || st.Toast == nil || st.Toast.Text != "ctime order reversed  ·  oldest saved first" || st.Toast.Error {
		t.Fatalf("ctime oldest order=%q toast=%+v", st.Order.Sort, st.Toast)
	}
	if st.Current == nil || st.Current.Name != "01.png" || st.Current.Index != 1 {
		t.Errorf("ctime-oldest current = %+v", st.Current)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "natural" || st.Toast == nil || st.Toast.Text != "ctime order off  ·  natural order" || st.Toast.Error {
		t.Fatalf("ctime off order=%q toast=%+v", st.Order.Sort, st.Toast)
	}

	// random toggle keeps current, changes mode, snapshot unchanged.
	snapRand := st.Snapshot
	revRand := st.Revision
	st = mustAct(t, h, st.Session, map[string]any{"action": "random"}, nil)
	if st.Order.Mode != "random" || st.Toast == nil || st.Toast.Text != "Random mode on  ·  3 images" || st.Toast.Error {
		t.Fatalf("random on mode=%q toast=%+v", st.Order.Mode, st.Toast)
	}
	if st.Snapshot != snapRand {
		t.Errorf("random toggle changed snapshot %d -> %d", snapRand, st.Snapshot)
	}
	if st.Revision <= revRand {
		t.Errorf("random toggle did not bump revision")
	}
	if st.Current == nil || st.Current.Name != "01.png" {
		t.Errorf("random toggle changed current: %+v", st.Current)
	}
	curIdx := st.Current.Index
	st = mustAct(t, h, st.Session, map[string]any{"action": "random"}, nil)
	wantNormalToast := fmt.Sprintf("Normal order  ·  %d / 3", curIdx)
	if st.Order.Mode != "normal" || st.Toast == nil || st.Toast.Text != wantNormalToast || st.Toast.Error {
		t.Fatalf("random off mode=%q toast=%+v want %q", st.Order.Mode, st.Toast, wantNormalToast)
	}
	if st.Current == nil || st.Current.Name != "01.png" {
		t.Errorf("random off changed current: %+v", st.Current)
	}
}

func TestRandomWrapOffBoundary(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	writePNG(t, filepath.Join(root, "02.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
		cfg.Mode = "random"
		cfg.Wrap = false
	}, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Order.Mode != "random" || st.Current == nil {
		t.Fatalf("random initial = %+v", st)
	}
	// With 2 entries and wrap off, two distinct items are visited before the boundary.
	seen := map[string]bool{st.Current.Name: true}
	for i := 0; i < 2; i++ {
		st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
		if st.Current != nil {
			seen[st.Current.Name] = true
		}
	}
	if len(seen) != 2 {
		t.Fatalf("random sequence did not visit both entries: %v", seen)
	}
	// Now at a boundary or replay; exhaustively ensure a boundary toast eventually appears.
	var gotBoundary string
	for i := 0; i < 4; i++ {
		st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
		if st.Toast != nil && strings.Contains(st.Toast.Text, "wrap is off") {
			gotBoundary = st.Toast.Text
			break
		}
	}
	if gotBoundary != "End of shuffle cycle (wrap is off)" {
		t.Errorf("random forward boundary toast = %q", gotBoundary)
	}
	for i := 0; i < 4; i++ {
		st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, nil)
		if st.Toast != nil && strings.Contains(st.Toast.Text, "wrap is off") {
			gotBoundary = st.Toast.Text
			if gotBoundary == "Start of shuffle history (wrap is off)" {
				break
			}
		}
	}
	if gotBoundary != "Start of shuffle history (wrap is off)" {
		t.Errorf("random backward boundary toast = %q", gotBoundary)
	}
}

func TestCTimeBaseSortLabels(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
		cfg.Sort = "size"
	}, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Order.Sort != "size" {
		t.Fatalf("initial sort = %q", st.Order.Sort)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "ctime" || st.Toast.Text != "ctime order on  ·  newest saved first" {
		t.Fatalf("ctime1 = %q %+v", st.Order.Sort, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "ctime-oldest" || st.Toast.Text != "ctime order reversed  ·  oldest saved first" {
		t.Fatalf("ctime2 = %q %+v", st.Order.Sort, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "ctime"}, nil)
	if st.Order.Sort != "size" || st.Toast.Text != "ctime order off  ·  size order (largest first)" {
		t.Fatalf("ctime3 = %q %+v", st.Order.Sort, st.Toast)
	}

	// Configured ctime sort falls back to natural on the third state.
	root2 := t.TempDir()
	writePNG(t, filepath.Join(root2, "01.png"), 2, 2)
	s2 := newTestServer(t, root2, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
		cfg.Sort = "ctime"
	}, nil, "")
	h2 := s2.Handler()
	st2 := createSession(t, h2, nil)
	st2 = mustAct(t, h2, st2.Session, map[string]any{"action": "ctime"}, nil)
	if st2.Order.Sort != "ctime-oldest" {
		t.Fatalf("configured ctime cycle 1 sort = %q", st2.Order.Sort)
	}
	st2 = mustAct(t, h2, st2.Session, map[string]any{"action": "ctime"}, nil)
	if st2.Order.Sort != "natural" || st2.Toast.Text != "ctime order off  ·  natural order" {
		t.Fatalf("configured ctime cycle 2 sort = %q toast=%+v", st2.Order.Sort, st2.Toast)
	}
}

func TestEmptyAndAllFailedSemantics(t *testing.T) {
	// Empty folder.
	emptyRoot := t.TempDir()
	s := newTestServer(t, emptyRoot, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if !st.Empty || st.AllFailed || st.Current != nil || st.FirstError != "" || st.Toast != nil {
		t.Fatalf("empty state = %+v", st)
	}
	if st.Revision != 1 || st.Snapshot != 1 {
		t.Errorf("empty rev/snap = %d/%d", st.Revision, st.Snapshot)
	}
	for _, action := range []string{"next", "prev", "first", "last", "random", "ctime", "rotate", "image_error"} {
		body := map[string]any{"action": action}
		if action == "rotate" {
			body["delta"] = 90
		}
		st = mustAct(t, h, st.Session, body, nil)
		if st.Toast != nil || st.Current != nil || st.Revision != 1 || st.Snapshot != 1 {
			t.Errorf("empty %s = toast %+v current %+v rev %d snap %d", action, st.Toast, st.Current, st.Revision, st.Snapshot)
		}
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "rescan"}, nil)
	if st.Toast == nil || st.Toast.Text != "Rescanned  ·  no images found" || st.Toast.Error {
		t.Errorf("rescan empty toast = %+v", st.Toast)
	}
	if st.Revision != 2 || st.Snapshot != 2 || !st.Empty || st.Current != nil {
		t.Errorf("rescan empty state = %+v", st)
	}

	// Folder with only corrupt image.
	badRoot := t.TempDir()
	writeBytes(t, filepath.Join(badRoot, "01-corrupt.jpg"), []byte("definitely not an image"))
	s2 := newTestServer(t, badRoot, nil, nil, "")
	h2 := s2.Handler()
	cookie := authCookie(t, s2)
	st = createSession(t, h2, cookie)
	if st.Empty || !st.AllFailed || st.Current != nil || st.Toast != nil {
		t.Fatalf("all failed create = %+v", st)
	}
	if st.FirstError != "01-corrupt.jpg: unsupported image format" {
		t.Errorf("first_error = %q", st.FirstError)
	}
	for _, action := range []string{"next", "prev", "first", "last", "rotate", "image_error"} {
		body := map[string]any{"action": action}
		if action == "rotate" {
			body["delta"] = 90
		}
		st = mustAct(t, h2, st.Session, body, cookie)
		if st.Toast != nil || !st.AllFailed || st.Current != nil || st.Revision != 1 || st.Snapshot != 1 {
			t.Errorf("all_failed %s = %+v", action, st)
		}
	}
	// GET state never returns a toast.
	code, gst, raw := getState(t, h2, st.Session, cookie)
	if code != http.StatusOK || gst.Toast != nil || !gst.AllFailed || gst.FirstError != "01-corrupt.jpg: unsupported image format" {
		t.Errorf("all_failed GET = %d %q", code, raw)
	}
	// Rescan retries the corrupt file and still all failed, with error toast.
	st = mustAct(t, h2, st.Session, map[string]any{"action": "rescan"}, cookie)
	if st.Toast == nil || !st.Toast.Error || !strings.HasPrefix(st.Toast.Text, "Skipped 01-corrupt.jpg  —  ") {
		t.Errorf("rescan corrupt toast = %+v", st.Toast)
	}
	if !st.AllFailed || st.Current != nil || st.Snapshot != 2 || st.Revision != 2 {
		t.Errorf("rescan corrupt state = %+v rev=%d snap=%d", st, st.Revision, st.Snapshot)
	}
	// Replace the corrupt file with a valid image and rescan.
	writePNG(t, filepath.Join(badRoot, "01-corrupt.jpg"), 3, 2)
	st = mustAct(t, h2, st.Session, map[string]any{"action": "rescan"}, cookie)
	if st.Toast == nil || st.Toast.Text != "Rescanned  ·  1 image" || st.Toast.Error {
		t.Errorf("recovery rescan toast = %+v", st.Toast)
	}
	if st.AllFailed || st.Current == nil || st.Current.Name != "01-corrupt.jpg" || st.Current.Width != 3 || st.Current.Height != 2 || st.Current.Format != "png" || st.FirstError != "" {
		t.Errorf("recovery rescan state = %+v current=%+v", st, st.Current)
	}
	if st.Snapshot != 3 || st.Revision != 3 {
		t.Errorf("recovery rev/snap = %d/%d", st.Revision, st.Snapshot)
	}
}

func TestSkipCorruptAndImageError(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 4, 3)
	writeBytes(t, filepath.Join(root, "02-corrupt.jpg"), []byte("not an image at all"))
	writePNG(t, filepath.Join(root, "03.png"), 5, 3)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Current == nil || st.Current.Name != "01.png" || st.Toast != nil || st.AllFailed {
		t.Fatalf("initial = %+v", st)
	}

	// next skips the corrupt file and reports the skip error.
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current == nil || st.Current.Name != "03.png" || st.Current.Index != 3 {
		t.Fatalf("next skipped to = %+v", st.Current)
	}
	wantToast := "Skipped 02-corrupt.jpg  —  unsupported image format"
	if st.Toast == nil || st.Toast.Text != wantToast || !st.Toast.Error {
		t.Errorf("skip toast = %+v, want %q error", st.Toast, wantToast)
	}
	if st.AllFailed || st.FirstError != "02-corrupt.jpg: unsupported image format" {
		t.Errorf("after skip allFailed=%v firstError=%q", st.AllFailed, st.FirstError)
	}
	if st.Snapshot != 1 || st.Revision != 2 {
		t.Errorf("after skip rev/snap = %d/%d", st.Revision, st.Snapshot)
	}

	// Navigating again skips already failed entries silently.
	st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, nil)
	if st.Current == nil || st.Current.Name != "01.png" || st.Toast != nil {
		t.Errorf("prev across failed = %+v toast=%+v", st.Current, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current == nil || st.Current.Name != "03.png" || st.Toast != nil {
		t.Errorf("next across failed = %+v toast=%+v", st.Current, st.Toast)
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "first"}, nil)
	if st.Current == nil || st.Current.Name != "01.png" || st.Toast != nil {
		t.Errorf("first = %+v toast=%+v", st.Current, st.Toast)
	}

	// image_error marks current failed with the corrupt message and skips.
	st = mustAct(t, h, st.Session, map[string]any{"action": "image_error"}, nil)
	if st.Current == nil || st.Current.Name != "03.png" {
		t.Fatalf("image_error current = %+v", st.Current)
	}
	wantErr := "Skipped 01.png  —  could not decode image (file may be corrupt)"
	if st.Toast == nil || st.Toast.Text != wantErr || !st.Toast.Error {
		t.Errorf("image_error toast = %+v, want %q", st.Toast, wantErr)
	}
	if st.FirstError != "02-corrupt.jpg: unsupported image format" {
		t.Errorf("first_error changed: %q", st.FirstError)
	}
	// image_error on the remaining valid entry leaves all_failed.
	st = mustAct(t, h, st.Session, map[string]any{"action": "image_error"}, nil)
	if st.Current != nil || !st.AllFailed || st.Empty {
		t.Fatalf("all image_error current=%+v allFailed=%v", st.Current, st.AllFailed)
	}
	if st.Toast == nil || st.Toast.Text != "Skipped 03.png  —  could not decode image (file may be corrupt)" || !st.Toast.Error {
		t.Errorf("last image_error toast = %+v", st.Toast)
	}
	code, gst, raw := getState(t, h, st.Session, nil)
	if code != http.StatusOK || gst.Toast != nil || !gst.AllFailed || gst.Current != nil {
		t.Errorf("GET after all failed = %d %q", code, raw)
	}

	// Restore the corrupt file and rescan recovers.
	writePNG(t, filepath.Join(root, "02-corrupt.jpg"), 2, 2)
	st = mustAct(t, h, st.Session, map[string]any{"action": "rescan"}, nil)
	if st.AllFailed || st.Current == nil || st.FirstError != "" {
		t.Fatalf("rescan recovery = %+v current=%+v", st, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Rescanned  ·  3 images" || st.Toast.Error {
		t.Errorf("rescan recovery toast = %+v", st.Toast)
	}
}

func TestImageErrorSingleEntry(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "only.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	st = mustAct(t, h, st.Session, map[string]any{"action": "image_error"}, nil)
	if st.Current != nil || !st.AllFailed || st.Empty {
		t.Fatalf("single image_error = %+v", st)
	}
	if st.Toast == nil || st.Toast.Text != "Skipped only.png  —  could not decode image (file may be corrupt)" || !st.Toast.Error {
		t.Errorf("toast = %+v", st.Toast)
	}
	if st.FirstError != "only.png: could not decode image (file may be corrupt)" {
		t.Errorf("first_error = %q", st.FirstError)
	}
}

func TestTooLargeImageHeaderAndMissingFile(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01-large.png"), 1200, 1000) // 1.2 MP
	writePNG(t, filepath.Join(root, "02-small.png"), 4, 3)
	s := newTestServer(t, root, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
		cfg.MaxImageMegapixels = 1
	}, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Current == nil || st.Current.Name != "02-small.png" {
		t.Fatalf("too-large skip current = %+v", st.Current)
	}
	if st.FirstError != "01-large.png: image exceeds the 1 MP limit" {
		t.Errorf("first_error = %q", st.FirstError)
	}
	if st.Toast != nil || st.AllFailed {
		t.Errorf("create state toast/allFailed = %+v/%v", st.Toast, st.AllFailed)
	}
	// first jumps to failed entry and auto-skips with the stored reason toast.
	st = mustAct(t, h, st.Session, map[string]any{"action": "first"}, nil)
	if st.Current == nil || st.Current.Name != "02-small.png" {
		t.Errorf("first -> %+v", st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Skipped 01-large.png  —  image exceeds the 1 MP limit" || !st.Toast.Error {
		t.Errorf("first toast = %+v", st.Toast)
	}

	// Missing file after startup scan is classified as file no longer exists.
	root2 := t.TempDir()
	writePNG(t, filepath.Join(root2, "01.png"), 2, 2)
	writePNG(t, filepath.Join(root2, "02.png"), 2, 2)
	s2 := newTestServer(t, root2, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h2 := s2.Handler()
	st2 := createSession(t, h2, nil)
	if err := os.Remove(filepath.Join(root2, "02.png")); err != nil {
		t.Fatal(err)
	}
	st2 = mustAct(t, h2, st2.Session, map[string]any{"action": "next"}, nil)
	if st2.Toast == nil || st2.Toast.Text != "Skipped 02.png  —  file no longer exists" || !st2.Toast.Error {
		t.Errorf("missing file toast = %+v", st2.Toast)
	}
	if st2.Current == nil || st2.Current.Name != "01.png" || st2.AllFailed {
		t.Errorf("missing file current = %+v allFailed=%v", st2.Current, st2.AllFailed)
	}
}

func TestRescanAndSnapshotImageURLs(t *testing.T) {
	root := t.TempDir()
	pngData := writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Current == nil || st.Snapshot != 1 {
		t.Fatalf("initial = %+v", st)
	}
	oldURL := st.Current.ImageURL
	rec := imageReq(t, h, http.MethodGet, oldURL, nil, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pngData) {
		t.Fatalf("old image = %d", rec.Code)
	}

	// Add a second image and rescan.
	writePNG(t, filepath.Join(root, "02.png"), 3, 2)
	st = mustAct(t, h, st.Session, map[string]any{"action": "rescan"}, nil)
	if st.Toast == nil || st.Toast.Text != "Rescanned  ·  2 images" || st.Toast.Error {
		t.Errorf("rescan toast = %+v", st.Toast)
	}
	if st.Snapshot != 2 || st.Current == nil || st.Current.Count != 2 || st.Current.Name != "01.png" {
		t.Errorf("rescan state = %+v current=%+v", st, st.Current)
	}
	if st.Snapshot != 2 || st.Current.ImageURL == oldURL || !strings.Contains(st.Current.ImageURL, "/images/2/") {
		t.Errorf("new image URL = %q", st.Current.ImageURL)
	}
	// Old snapshot image URL is now invalid; new one works.
	rec = imageReq(t, h, http.MethodGet, oldURL, nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("stale snapshot image = %d, want 404", rec.Code)
	}
	rec = imageReq(t, h, http.MethodGet, st.Current.ImageURL, nil, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("new snapshot image = %d", rec.Code)
	}

	// A corrupt file URL returns 404.
	writeBytes(t, filepath.Join(root, "03-corrupt.png"), []byte("nope"))
	st = mustAct(t, h, st.Session, map[string]any{"action": "rescan"}, nil)
	// Current stays 01.png; index 2 is corrupt; check URL snapshot 3 index 2.
	corruptURL := fmt.Sprintf("/api/sessions/%s/images/%d/2", st.Session, st.Snapshot)
	rec = imageReq(t, h, http.MethodGet, corruptURL, nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("corrupt image URL = %d, want 404", rec.Code)
	}
}

func TestSessionSettingsReflectConfig(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
		cfg.FitUpscale = true
		cfg.Resample = "nearest"
		cfg.Background = "#aabbcc"
		cfg.ShowInfo = true
		cfg.PrefetchCount = 3
	}, nil, "")
	st := createSession(t, s.Handler(), nil)
	want := settingsJSON{FitUpscale: true, Resample: "nearest", Background: "#aabbcc", ShowInfo: true, PrefetchCount: 3}
	if st.Settings != want {
		t.Errorf("settings = %+v, want %+v", st.Settings, want)
	}
}

func TestStartupMissingManualEntryAndAutoScan(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing.png")
	s, err := New(Options{
		Config:  func() config.Config { c := testConfig(root); c.Web.Mode = "open"; return c }(),
		RootDir: root,
		Entries: []scan.Entry{{Path: missing, Name: "missing.png"}},
	})
	if err != nil {
		t.Fatalf("New missing entry: %v", err)
	}
	defer s.Close()
	st := createSession(t, s.Handler(), nil)
	if st.Empty || !st.AllFailed || st.Current != nil || st.Toast != nil {
		t.Fatalf("missing entry state = %+v", st)
	}
	if st.FirstError != "missing.png: file no longer exists" {
		t.Errorf("missing entry first_error = %q", st.FirstError)
	}

	// Entries nil auto-scans the startup folder.
	root2 := t.TempDir()
	writePNG(t, filepath.Join(root2, "01.png"), 2, 2)
	cfg2 := testConfig(root2)
	cfg2.Web.Mode = "open"
	s2, err := New(Options{Config: cfg2, RootDir: root2})
	if err != nil {
		t.Fatalf("New nil entries: %v", err)
	}
	defer s2.Close()
	st2 := createSession(t, s2.Handler(), nil)
	if st2.Current == nil || st2.Current.Name != "01.png" || st2.Current.Count != 1 {
		t.Errorf("auto-scan state = %+v", st2.Current)
	}
}

func TestImageEndpointsFormats(t *testing.T) {
	for format, wantCT := range map[string]string{
		"jpeg": "image/jpeg",
		"png":  "image/png",
		"gif":  "image/gif",
		"webp": "image/webp",
		"bmp":  "image/bmp",
		"tiff": "image/tiff",
	} {
		if got := imageContentType(format); got != wantCT {
			t.Errorf("imageContentType(%q) = %q, want %q", format, got, wantCT)
		}
	}
	if got := imageContentType("unknown"); got != "" {
		t.Errorf("imageContentType(unknown) = %q", got)
	}

	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	gifData := writeGIF(t, filepath.Join(root, "02.gif"), 3, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	st := createSession(t, h, nil)
	st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
	if st.Current == nil || st.Current.Format != "gif" || st.Current.Name != "02.gif" {
		t.Fatalf("gif current = %+v", st.Current)
	}
	rec := imageReq(t, h, http.MethodGet, st.Current.ImageURL, nil, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/gif" || !bytes.Equal(rec.Body.Bytes(), gifData) {
		t.Errorf("gif endpoint status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestInitialPathSelection(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	writePNG(t, filepath.Join(root, "02.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, filepath.Join(root, "02.png"))
	st := createSession(t, s.Handler(), nil)
	if st.Current == nil || st.Current.Name != "02.png" || st.Current.Index != 2 {
		t.Fatalf("initial path selection = %+v", st.Current)
	}
}
