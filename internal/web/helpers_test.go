package web

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"spixr/internal/config"
	"spixr/internal/scan"
)

func setupEnv(t *testing.T) (stateDir, homeDir string) {
	t.Helper()
	stateDir = t.TempDir()
	homeDir = t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	return stateDir, homeDir
}

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func makeImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 37), G: uint8(y * 53), B: 180, A: 255})
		}
	}
	return img
}

func writePNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, makeImage(w, h)); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	writeBytes(t, path, buf.Bytes())
	return buf.Bytes()
}

func writeJPEG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, makeImage(w, h), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	writeBytes(t, path, buf.Bytes())
	return buf.Bytes()
}

func writeGIF(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{0, 0, 0, 255},
		color.RGBA{255, 0, 0, 255},
		color.RGBA{0, 255, 0, 255},
		color.RGBA{0, 0, 255, 255},
	}
	img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetColorIndex(x, y, uint8((x+y)%len(pal)))
		}
	}
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	writeBytes(t, path, buf.Bytes())
	return buf.Bytes()
}

func testConfig(root string) config.Config {
	cfg := config.Default()
	cfg.StartDir = root
	cfg.Web = config.WebConfig{
		Mode:      "token",
		Bind:      "127.0.0.1",
		Port:      7749,
		PublicURL: "",
		Roots:     nil,
	}
	return cfg
}

func newTestServer(t *testing.T, root string, mutate func(*config.Config), entries []scan.Entry, initialPath string) *Server {
	t.Helper()
	setupEnv(t)
	cfg := testConfig(root)
	if mutate != nil {
		mutate(&cfg)
	}
	if entries == nil {
		var err error
		entries, err = scan.Scan(root, scan.Options{
			Recursive:     cfg.Recursive,
			IncludeHidden: cfg.IncludeHidden,
			Sort:          cfg.Sort,
		})
		if err != nil {
			t.Fatalf("scan root: %v", err)
		}
	}
	s, err := New(Options{Config: cfg, RootDir: root, Entries: entries, InitialPath: initialPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func doReq(t *testing.T, h http.Handler, req *http.Request, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func jsonReq(t *testing.T, h http.Handler, method, target string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rbody []byte
	if body != nil {
		var err error
		rbody, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(rbody))
	req.Header.Set("Content-Type", "application/json")
	return doReq(t, h, req, cookie)
}

func authCookie(t *testing.T, s *Server) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": s.Token()})
	req := httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("auth status = %d, body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("auth cookies = %v, want 1", cookies)
	}
	return cookies[0]
}

func createSession(t *testing.T, h http.Handler, cookie *http.Cookie) stateJSON {
	t.Helper()
	rec := jsonReq(t, h, http.MethodPost, "/api/sessions", map[string]any{}, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create session status = %d body=%s", rec.Code, rec.Body.String())
	}
	var st stateJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v body=%s", err, rec.Body.String())
	}
	return st
}

func getState(t *testing.T, h http.Handler, sid string, cookie *http.Cookie) (int, stateJSON, string) {
	t.Helper()
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, "/api/sessions/"+sid, nil), cookie)
	var st stateJSON
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	return rec.Code, st, rec.Body.String()
}

func act(t *testing.T, h http.Handler, sid string, body map[string]any, cookie *http.Cookie) (int, stateJSON, string) {
	t.Helper()
	rec := jsonReq(t, h, http.MethodPost, "/api/sessions/"+sid+"/actions", body, cookie)
	var st stateJSON
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	return rec.Code, st, rec.Body.String()
}

func mustAct(t *testing.T, h http.Handler, sid string, body map[string]any, cookie *http.Cookie) stateJSON {
	t.Helper()
	code, st, raw := act(t, h, sid, body, cookie)
	if code != http.StatusOK {
		t.Fatalf("action %v status = %d body=%s", body, code, raw)
	}
	return st
}

func imageReq(t *testing.T, h http.Handler, method, target string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return doReq(t, h, req, cookie)
}

func authHeaderCheck(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") || !strings.Contains(got, "frame-ancestors 'none'") {
		t.Errorf("missing/incorrect CSP: %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}
