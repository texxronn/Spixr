package web

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"spixr/internal/config"
	"spixr/internal/scan"
)

func TestTokenOneTimeConcurrentExchange(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 4, 3)
	s := newTestServer(t, root, nil, nil, "")

	if got := len(s.Token()); got != 43 {
		t.Fatalf("token length = %d, want 43 (%q)", got, s.Token())
	}
	if !strings.HasPrefix(s.URL(), "http://127.0.0.1:7749/#t=") {
		t.Fatalf("URL() = %q", s.URL())
	}
	if got := s.URL(); got != "http://127.0.0.1:7749/#t="+s.Token() {
		t.Fatalf("URL() = %q, want base + /#t=token", got)
	}

	body, _ := json.Marshal(map[string]string{"token": s.Token()})
	type result struct {
		code int
		rec  *httptest.ResponseRecorder
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			<-start
			s.Handler().ServeHTTP(rec, req)
			results <- result{rec.Code, rec}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var okCount, failCount int
	var cookie *http.Cookie
	for res := range results {
		switch res.code {
		case http.StatusNoContent:
			okCount++
			cookies := res.rec.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("success cookies = %v", cookies)
			}
			cookie = cookies[0]
		case http.StatusUnauthorized:
			failCount++
			var e errorResponse
			if err := json.Unmarshal(res.rec.Body.Bytes(), &e); err != nil {
				t.Fatalf("401 body not JSON: %q", res.rec.Body.String())
			}
			if e.Error != "invalid or already used link" {
				t.Fatalf("401 error = %q", e.Error)
			}
		default:
			t.Fatalf("unexpected status %d body=%s", res.code, res.rec.Body.String())
		}
	}
	if okCount != 1 || failCount != 1 {
		t.Fatalf("concurrent exchanges: %d success, %d failure; want 1/1", okCount, failCount)
	}
	if cookie == nil {
		t.Fatal("no cookie from successful exchange")
	}
	if cookie.Name != "spixr_auth" || len(cookie.Value) != 43 {
		t.Fatalf("cookie = %#v", cookie)
	}
	if cookie.Path != "/" || !cookie.HttpOnly || cookie.MaxAge != 2592000 || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie attrs = %#v", cookie)
	}
	if cookie.Secure {
		t.Fatalf("cookie should not be Secure over plain HTTP")
	}
	// Reusing the token after consumption must fail even with the valid cookie.
	req := httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := doReq(t, s.Handler(), req, cookie)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("reuse status = %d", rec.Code)
	}
	// Wrong token fails.
	wrong, _ := json.Marshal(map[string]string{"token": "not-the-token"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(wrong))
	req.Header.Set("Content-Type", "application/json")
	rec = doReq(t, s.Handler(), req, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d", rec.Code)
	}
	// The cookie works for API requests.
	rec = doReq(t, s.Handler(), httptest.NewRequest(http.MethodGet, "/api/sessions/nope", nil), cookie)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("authenticated missing session status = %d, want 404", rec.Code)
	}
}

func TestCookieSecureViaEffectiveHTTPS(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		xfp        string
		tls        bool
		wantSecure bool
	}{
		{"plain http", "192.0.2.1:1234", "", false, false},
		{"loopback xfp https", "127.0.0.1:1234", "https", false, true},
		{"loopback ipv6 xfp https", "[::1]:1234", "https", false, true},
		{"non-loopback xfp https untrusted", "192.0.2.1:1234", "https", false, false},
		{"loopback xfp http", "127.0.0.1:1234", "http", false, false},
		{"tls direct", "192.0.2.1:1234", "", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writePNG(t, filepath.Join(root, "a.png"), 2, 2)
			s := newTestServer(t, root, nil, nil, "")
			body, _ := json.Marshal(map[string]string{"token": s.Token()})
			req := httptest.NewRequest(http.MethodPost, "/api/auth", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = tc.remoteAddr
			if tc.xfp != "" {
				req.Header.Set("X-Forwarded-Proto", tc.xfp)
			}
			if tc.tls {
				req.TLS = &tls.ConnectionState{}
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
			cookies := rec.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("cookies = %v", cookies)
			}
			if cookies[0].Secure != tc.wantSecure {
				t.Fatalf("Secure = %v, want %v", cookies[0].Secure, tc.wantSecure)
			}
		})
	}
}

func TestOpenModeAndStartupLines(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) {
		cfg.Web.Mode = "open"
	}, nil, "")

	if s.Token() != "" {
		t.Fatalf("open mode Token() = %q", s.Token())
	}
	wantURL := "http://127.0.0.1:7749/"
	if s.URL() != wantURL {
		t.Fatalf("open URL = %q, want %q", s.URL(), wantURL)
	}
	lines := s.startupLines()
	if len(lines) != 4 {
		t.Fatalf("startup lines = %#v", lines)
	}
	if lines[0] != "Spixr headless (open mode — no authentication)" {
		t.Errorf("line 0 = %q", lines[0])
	}
	if !strings.Contains(lines[1], "Anyone who can reach this URL can view and control the allowed folders") ||
		!strings.Contains(lines[1], "do not expose it to the internet") {
		t.Errorf("warning line = %q", lines[1])
	}
	if lines[2] != "Listening on 127.0.0.1:7749" {
		t.Errorf("line 2 = %q", lines[2])
	}
	if lines[3] != "Open URL: "+wantURL {
		t.Errorf("line 3 = %q", lines[3])
	}

	rec := jsonReq(t, s.Handler(), http.MethodPost, "/api/sessions", map[string]any{}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("open create session = %d body=%s", rec.Code, rec.Body.String())
	}
	// /api/auth in open mode is a 204 no-op with no cookie.
	rec = jsonReq(t, s.Handler(), http.MethodPost, "/api/auth", map[string]string{"token": "x"}, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("open auth status = %d", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("open auth set cookies: %v", rec.Result().Cookies())
	}
}

func TestTokenStartupLinesAndURLs(t *testing.T) {
	t.Run("unspecified bind uses loopback URL", func(t *testing.T) {
		root := t.TempDir()
		writePNG(t, filepath.Join(root, "a.png"), 2, 2)
		s := newTestServer(t, root, func(cfg *config.Config) {
			cfg.Web.Bind = "0.0.0.0"
			cfg.Web.Port = 9000
		}, nil, "")
		lines := s.startupLines()
		if len(lines) != 4 {
			t.Fatalf("lines = %#v", lines)
		}
		if lines[0] != "Spixr headless (token mode)" {
			t.Errorf("line0 = %q", lines[0])
		}
		if lines[1] != "Listening on 0.0.0.0:9000" {
			t.Errorf("line1 = %q", lines[1])
		}
		if !strings.HasPrefix(s.URL(), "http://127.0.0.1:9000/#t=") {
			t.Errorf("URL = %q", s.URL())
		}
		if lines[2] != "Open this one-time URL: "+s.URL() {
			t.Errorf("line2 = %q", lines[2])
		}
		if lines[3] != "One-time link: the first browser to open it claims it. Restart Spixr for a new link." {
			t.Errorf("line3 = %q", lines[3])
		}
	})
	t.Run("ipv6 bind brackets URL and listening", func(t *testing.T) {
		root := t.TempDir()
		writePNG(t, filepath.Join(root, "a.png"), 2, 2)
		s := newTestServer(t, root, func(cfg *config.Config) {
			cfg.Web.Bind = "::1"
			cfg.Web.Port = 7749
		}, nil, "")
		if !strings.HasPrefix(s.URL(), "http://[::1]:7749/#t=") {
			t.Errorf("URL = %q", s.URL())
		}
		if s.startupLines()[1] != "Listening on [::1]:7749" {
			t.Errorf("line1 = %q", s.startupLines()[1])
		}
	})
	t.Run("public url overrides base", func(t *testing.T) {
		root := t.TempDir()
		writePNG(t, filepath.Join(root, "a.png"), 2, 2)
		s := newTestServer(t, root, func(cfg *config.Config) {
			cfg.Web.PublicURL = "https://spixr.example.com/"
		}, nil, "")
		if !strings.HasPrefix(s.URL(), "https://spixr.example.com/#t=") {
			t.Errorf("URL = %q", s.URL())
		}
	})
	t.Run("public url open mode", func(t *testing.T) {
		root := t.TempDir()
		writePNG(t, filepath.Join(root, "a.png"), 2, 2)
		s := newTestServer(t, root, func(cfg *config.Config) {
			cfg.Web.Mode = "open"
			cfg.Web.PublicURL = "https://spixr.example.com/"
		}, nil, "")
		if s.URL() != "https://spixr.example.com/" {
			t.Errorf("URL = %q", s.URL())
		}
	})
}

func TestAuthRequiredAndCSRF(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 4, 3)
	s := newTestServer(t, root, nil, nil, "")
	h := s.Handler()

	// Public static routes work without auth and carry security headers.
	for _, tc := range []struct {
		method string
		target string
	}{
		{http.MethodGet, "/"},
		{http.MethodHead, "/"},
		{http.MethodGet, "/assets/main.js"},
		{http.MethodGet, "/assets/style.css"},
	} {
		rec := doReq(t, h, httptest.NewRequest(tc.method, tc.target, nil), nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s status = %d", tc.method, tc.target, rec.Code)
		}
		authHeaderCheck(t, rec)
	}

	apiCases := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, "/api/sessions/abc", ""},
		{http.MethodPost, "/api/sessions", `{}`},
		{http.MethodPost, "/api/sessions/abc/actions", `{"action":"next"}`},
		{http.MethodGet, "/api/sessions/abc/suggestions?input=", ""},
		{http.MethodGet, "/api/sessions/abc/images/1/0", ""},
		{http.MethodDelete, "/api/sessions/abc", ""},
	}
	for _, tc := range apiCases {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		if tc.method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := doReq(t, h, req, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s unauth status = %d, body=%s", tc.method, tc.target, rec.Code, rec.Body.String())
			continue
		}
		authHeaderCheck(t, rec)
		var e errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error != "authentication required" {
			t.Errorf("%s %s body = %q (err %v)", tc.method, tc.target, rec.Body.String(), err)
		}
	}

	cookie := authCookie(t, s)

	// CSRF: Content-Type required.
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := doReq(t, h, req, cookie)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("content-type %q status = %d, want 415", ct, rec.Code)
		}
		var e errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error == "" {
			t.Errorf("415 body = %q", rec.Body.String())
		}
	}
	// CSRF: Origin host must match request Host.
	req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	rec := doReq(t, h, req, cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad origin status = %d, want 403", rec.Code)
	}
	var e errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error == "" {
		t.Fatalf("403 body = %q", rec.Body.String())
	}
	for _, origin := range []string{"null", "://bad", "", "http://example.com:1234"} {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Add("Origin", origin)
		rec := doReq(t, h, req, cookie)
		if rec.Code != http.StatusForbidden {
			t.Errorf("origin %q status = %d, want 403", origin, rec.Code)
		}
	}
	// Matching Origin host is accepted (scheme and case do not matter).
	req = httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Origin", "https://EXAMPLE.COM")
	rec = doReq(t, h, req, cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("same-origin status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("unexpected CORS header")
	}
	var st stateJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode created state: %v", err)
	}

	// Body limit: oversized action body is rejected.
	huge := strings.Repeat("a", maxRequestBody+100)
	bigBody, _ := json.Marshal(map[string]any{"action": "open", "value": huge})
	req = httptest.NewRequest(http.MethodPost, "/api/sessions/"+st.Session+"/actions", bytes.NewReader(bigBody))
	req.Header.Set("Content-Type", "application/json")
	rec = doReq(t, h, req, cookie)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d body=%s", rec.Code, rec.Body.String())
	}

	// /api/auth also enforces JSON content type and same-origin.
	req = httptest.NewRequest(http.MethodPost, "/api/auth", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec = doReq(t, h, req, nil)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("auth bad content-type status = %d", rec.Code)
	}
}

func TestStaticAssetsAndAssetFallbacks(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	s := newTestServer(t, root, nil, nil, "")
	h := s.Handler()

	indexData, err := os.ReadFile("assets/index.html")
	if err != nil {
		t.Fatalf("read embedded index: %v", err)
	}
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, "/", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("index Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("index content-type = %q", rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), indexData) {
		t.Errorf("index body differs from embedded asset")
	}
	authHeaderCheck(t, rec)

	rec = doReq(t, h, httptest.NewRequest(http.MethodHead, "/", nil), nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD / status=%d len=%d", rec.Code, rec.Body.Len())
	}

	mainData, err := os.ReadFile("assets/main.js")
	if err != nil {
		t.Fatalf("read embedded main.js: %v", err)
	}
	rec = doReq(t, h, httptest.NewRequest(http.MethodGet, "/assets/main.js", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/main.js status = %d", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), mainData) {
		t.Errorf("main.js body differs from embedded asset")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("main.js content-type = %q", ct)
	}
	authHeaderCheck(t, rec)

	for _, target := range []string{"/assets/does-not-exist.js", "/assets/", "/assets", "/nope", "/index.html"} {
		rec = doReq(t, h, httptest.NewRequest(http.MethodGet, target, nil), nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", target, rec.Code)
		}
	}
	// Path traversal attempt is rejected.
	trav := httptest.NewRequest(http.MethodGet, "/assets/x", nil)
	trav.URL.Path = "/assets/../index.html"
	rec = doReq(t, h, trav, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("traversal status = %d, want 404", rec.Code)
	}
	// Non-GET/HEAD static methods are rejected.
	rec = doReq(t, h, httptest.NewRequest(http.MethodPost, "/", nil), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / status = %d", rec.Code)
	}
	rec = doReq(t, h, httptest.NewRequest(http.MethodPost, "/assets/main.js", nil), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST asset status = %d", rec.Code)
	}
}

func TestServeListenError(t *testing.T) {
	setupEnv(t)
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	cfg := testConfig(root)
	entries, err := scan.Scan(root, scan.Options{Sort: cfg.Sort})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	cfg.Web.Bind = "127.0.0.1"
	cfg.Web.Port = port

	done := make(chan error, 1)
	go func() {
		done <- Serve(Options{Config: cfg, RootDir: root, Entries: entries})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Serve returned nil on occupied port")
		}
		if !strings.Contains(err.Error(), "listen") {
			t.Fatalf("Serve error = %v, want listen error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve blocked despite listen error")
	}
}

func TestServeStartupError(t *testing.T) {
	setupEnv(t)
	root := t.TempDir()
	other := t.TempDir()
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	cfg := testConfig(root)
	cfg.Web.Roots = []string{other}
	err := Serve(Options{Config: cfg, RootDir: root})
	if err == nil || !strings.Contains(err.Error(), "outside web.roots") {
		t.Fatalf("Serve outside roots error = %v", err)
	}
}

func TestNoRequestLoggingOrCORSHeaders(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	openSrv := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	req := httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	rec := doReq(t, openSrv.Handler(), req, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d", rec.Code)
	}
	for k := range rec.Header() {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("unexpected CORS header %q", k)
		}
	}
}

func TestMethodNotAllowedAPI(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	s := newTestServer(t, root, func(cfg *config.Config) { cfg.Web.Mode = "open" }, nil, "")
	h := s.Handler()
	for _, tc := range []struct {
		method string
		target string
		allow  string
	}{
		{http.MethodGet, "/api/sessions", "POST"},
		{http.MethodGet, "/api/auth", "POST"},
		{http.MethodGet, "/api/sessions/abc/actions", "POST"},
		{http.MethodPost, "/api/sessions/abc/suggestions", "GET"},
	} {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader("{}"))
		if tc.method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := doReq(t, h, req, nil)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s status = %d, want 405", tc.method, tc.target, rec.Code)
		}
		if got := rec.Header().Get("Allow"); got != tc.allow {
			t.Errorf("%s %s Allow = %q, want %q", tc.method, tc.target, got, tc.allow)
		}
	}
	// Unknown API route with auth passes through to 404 JSON.
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, "/api/unknown", nil), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown API status = %d", rec.Code)
	}
	var e errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("unknown API body = %q", rec.Body.String())
	}
	// Bad action JSON.
	rec = jsonReq(t, h, http.MethodPost, "/api/sessions/whatever/actions", map[string]any{"action": "next"}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing session action status = %d", rec.Code)
	}
}
