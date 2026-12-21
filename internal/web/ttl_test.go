package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"spixr/internal/config"
)

func TestSessionTTLAndRefreshOnEveryRequest(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	current := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return current }

	st := createSession(t, h, nil)
	sid := st.Session
	imageURL := st.Current.ImageURL

	current = current.Add(29 * time.Minute)
	if code, _, raw := getState(t, h, sid, nil); code != http.StatusOK {
		t.Fatalf("state after 29m = %d %s", code, raw)
	}
	current = current.Add(29 * time.Minute) // 29m since last refresh, 58m since create
	if code, _, raw := getState(t, h, sid, nil); code != http.StatusOK {
		t.Fatalf("state after refreshed 29m = %d %s", code, raw)
	}
	// Suggestions refresh.
	current = current.Add(20 * time.Minute)
	if got := suggestionsFor(t, h, sid, "", nil); len(got) == 0 {
		t.Errorf("no suggestions before expiry")
	}
	current = current.Add(20 * time.Minute)
	if rec := imageReq(t, h, http.MethodGet, imageURL, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("image after suggestions refresh = %d", rec.Code)
	}
	// Image request refreshed when it was served; 29m later still alive.
	current = current.Add(20*time.Minute + 10*time.Minute - time.Minute) // 29m
	if code, _, raw := getState(t, h, sid, nil); code != http.StatusOK {
		t.Fatalf("state after image refresh = %d %s", code, raw)
	}
	// Exactly 30m idle expires the session.
	current = current.Add(30 * time.Minute)
	code, _, raw := getState(t, h, sid, nil)
	if code != http.StatusNotFound || !strings.Contains(raw, "session not found") {
		t.Fatalf("expired state = %d %q", code, raw)
	}
	code, _, raw = act(t, h, sid, map[string]any{"action": "next"}, nil)
	if code != http.StatusNotFound || !strings.Contains(raw, "session not found") {
		t.Errorf("expired action = %d %q", code, raw)
	}
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, "/api/sessions/"+sid+"/suggestions?input=", nil), nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("expired suggestions = %d", rec.Code)
	}
	rec = imageReq(t, h, http.MethodGet, imageURL, nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("expired image = %d", rec.Code)
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("sessions after expiry = %d, want 0", n)
	}
}

func TestSessionMaxEvictionAndExpiryCleanup(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	current := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return current }

	sids := make([]string, 0, defaultMaxSessions+1)
	for i := 0; i < defaultMaxSessions; i++ {
		st := createSession(t, h, nil)
		sids = append(sids, st.Session)
	}
	s.mu.Lock()
	if len(s.sessions) != defaultMaxSessions {
		t.Fatalf("session count = %d, want %d", len(s.sessions), defaultMaxSessions)
	}
	s.mu.Unlock()

	// Touch session 0, making session 1 the least recently used.
	if code, _, raw := getState(t, h, sids[0], nil); code != http.StatusOK {
		t.Fatalf("touch session 0 = %d %s", code, raw)
	}
	newest := createSession(t, h, nil)
	s.mu.Lock()
	if len(s.sessions) != defaultMaxSessions {
		t.Errorf("session count after 17th = %d, want %d", len(s.sessions), defaultMaxSessions)
	}
	s.mu.Unlock()
	if code, _, _ := getState(t, h, sids[1], nil); code != http.StatusNotFound {
		t.Errorf("LRU session 1 status = %d, want 404", code)
	}
	if code, _, _ := getState(t, h, sids[0], nil); code != http.StatusOK {
		t.Errorf("touched session 0 status = %d, want 200", code)
	}
	if code, _, _ := getState(t, h, sids[defaultMaxSessions-1], nil); code != http.StatusOK {
		t.Errorf("recent session status = %d, want 200", code)
	}
	if code, _, _ := getState(t, h, newest.Session, nil); code != http.StatusOK {
		t.Errorf("newest session status = %d, want 200", code)
	}

	// Expired sessions are purged lazily when a new session is created.
	current = current.Add(31 * time.Minute)
	fresh := createSession(t, h, nil)
	s.mu.Lock()
	if len(s.sessions) != 1 {
		t.Errorf("session count after expiry purge = %d, want 1", len(s.sessions))
	}
	s.mu.Unlock()
	if code, _, _ := getState(t, h, sids[0], nil); code != http.StatusNotFound {
		t.Errorf("expired old session status = %d, want 404", code)
	}
	if code, _, _ := getState(t, h, fresh.Session, nil); code != http.StatusOK {
		t.Errorf("fresh session status = %d, want 200", code)
	}

	// Close clears all sessions.
	s.Close()
	if code, _, _ := getState(t, h, fresh.Session, nil); code != http.StatusNotFound {
		t.Errorf("session after Close = %d, want 404", code)
	}
	s.Close()
}

func TestConcurrentSessionCreateCapped(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()

	const total = 24
	start := make(chan struct{})
	codes := make(chan int, total)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			<-start
			h.ServeHTTP(rec, req)
			codes <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusCreated {
			t.Errorf("concurrent create status = %d, want 201", code)
		}
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n != defaultMaxSessions {
		t.Errorf("session count after concurrent creates = %d, want %d", n, defaultMaxSessions)
	}
}
