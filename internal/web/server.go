// Package web implements Spixr's headless HTTP server.
//
// The server serves the embedded frontend assets, exposes session/state JSON
// endpoints, validates and streams original image bytes, and enforces
// optional one-time-token authentication. It uses only the standard library
// HTTP stack and never imports Gio.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"spixr/internal/config"
	"spixr/internal/recent"
	"spixr/internal/scan"
)

const cspPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'"

// Options configures the headless web server.
type Options struct {
	Config      config.Config
	RootDir     string
	Entries     []scan.Entry
	InitialPath string
}

// Server is a headless Spixr HTTP server.
type Server struct {
	cfg       config.Config
	tokenMode bool

	// tokenHash is the only form of the one-time token kept for validation.
	// The raw token appears only in startupURL until Serve prints it.
	tokenHash [32]byte

	authMu      sync.Mutex
	tokenUsed   bool
	authCookies map[string]struct{}

	roots          []string
	startDir       string
	startupEntries []scan.Entry
	initialPath    string
	baseURL        string
	startupURL     string

	recentMu sync.Mutex
	recents  []string

	mu          sync.Mutex
	sessions    map[string]*session
	useSeq      uint64
	now         func() time.Time
	sessionTTL  time.Duration
	maxSessions int
}

// New validates the startup configuration and creates a web server without
// listening on a socket. Call Handler to serve requests.
func New(opts Options) (*Server, error) {
	cfg := opts.Config
	if cfg.Web.Mode == "" {
		cfg.Web.Mode = "token"
	}
	if cfg.Web.Bind == "" {
		cfg.Web.Bind = "127.0.0.1"
	}
	if cfg.Web.Port == 0 {
		cfg.Web.Port = 7749
	}

	roots, startDir, err := resolveRoots(cfg, opts.RootDir)
	if err != nil {
		return nil, err
	}

	s := &Server{
		cfg:         cfg,
		roots:       roots,
		startDir:    startDir,
		initialPath: opts.InitialPath,
		tokenMode:   cfg.Web.Mode != "open",
		sessions:    make(map[string]*session),
		now:         time.Now,
		sessionTTL:  defaultSessionTTL,
		maxSessions: defaultMaxSessions,
		authCookies: make(map[string]struct{}),
		recents:     recent.Load(),
	}
	s.baseURL = computeBaseURL(cfg.Web)
	if s.tokenMode {
		token, hash, err := generateOneTimeToken()
		if err != nil {
			return nil, fmt.Errorf("generate authentication token: %w", err)
		}
		s.tokenHash = hash
		s.startupURL = s.baseURL + "/#t=" + token
	} else {
		s.startupURL = s.baseURL + "/"
	}
	entries := opts.Entries
	if entries == nil {
		scanned, err := s.scanFiltered(startDir, cfg.Sort, cfg.Recursive, cfg.IncludeHidden)
		if err != nil {
			return nil, fmt.Errorf("scan startup folder: %w", err)
		}
		entries = scanned
	}
	s.startupEntries = s.filterStartupEntries(entries)
	s.rememberRecent(startDir)
	return s, nil
}

// URL returns the startup URL. In token mode it contains the one-time token
// fragment; in open mode it is the base URL with a trailing slash.
func (s *Server) URL() string { return s.startupURL }

// Token returns the one-time token in token mode, or "" in open mode.
func (s *Server) Token() string {
	if !s.tokenMode {
		return ""
	}
	const fragment = "#t="
	if i := strings.LastIndex(s.startupURL, fragment); i >= 0 {
		return s.startupURL[i+len(fragment):]
	}
	return ""
}

// Close releases in-memory sessions. It is safe to call more than once.
func (s *Server) Close() {
	s.mu.Lock()
	s.sessions = make(map[string]*session)
	s.mu.Unlock()
}

// Handler returns the HTTP handler for the server.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.handle)
}

func computeBaseURL(webCfg config.WebConfig) string {
	if pub := strings.TrimRight(strings.TrimSpace(webCfg.PublicURL), "/"); pub != "" {
		return pub
	}
	host := strings.TrimSpace(webCfg.Bind)
	switch host {
	case "", "0.0.0.0", "::", "[::]", "0:0:0:0:0:0:0:0":
		host = "127.0.0.1"
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	port := webCfg.Port
	if port == 0 {
		port = 7749
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func (s *Server) listenAddr() string {
	host := strings.TrimSpace(s.cfg.Web.Bind)
	if host == "" {
		host = "127.0.0.1"
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	port := s.cfg.Web.Port
	if port == 0 {
		port = 7749
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (s *Server) startupLines() []string {
	if s.tokenMode {
		return []string{
			"Spixr headless (token mode)",
			"Listening on " + s.listenAddr(),
			"Open this one-time URL: " + s.startupURL,
			"One-time link: the first browser to open it claims it. Restart Spixr for a new link.",
		}
	}
	return []string{
		"Spixr headless (open mode — no authentication)",
		"Anyone who can reach this URL can view and control the allowed folders. Use Caddy/Tailnet ACLs; do not expose it to the internet.",
		"Listening on " + s.listenAddr(),
		"Open URL: " + s.startupURL,
	}
}

// Serve starts the HTTP server, prints startup information to stdout, and
// blocks until SIGINT/SIGTERM before gracefully shutting down. It returns
// startup and listen errors.
func Serve(opts Options) error {
	s, err := New(opts)
	if err != nil {
		return err
	}
	addr := s.listenAddr()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	for _, line := range s.startupLines() {
		fmt.Fprintln(os.Stdout, line)
	}
	// The raw token is no longer needed after startup output; validation uses
	// only tokenHash.
	s.startupURL = ""
	s.baseURL = ""

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	httpServer := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()

	select {
	case err := <-errCh:
		s.Close()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			_ = httpServer.Close()
		}
		<-errCh
		s.Close()
		return nil
	}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", cspPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")

	path := r.URL.Path
	switch {
	case path == "/":
		s.handleIndex(w, r)
	case strings.HasPrefix(path, "/assets/"):
		s.handleAsset(w, r)
	case path == "/api/auth":
		s.handleAuth(w, r)
	case strings.HasPrefix(path, "/api/"):
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if r.Method == http.MethodPost && !checkJSONRequest(w, r) {
			return
		}
		s.routeAPI(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) routeAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/sessions" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.handleCreateSession(w, r)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/sessions/")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	sid := parts[0]
	switch len(parts) {
	case 1:
		switch r.Method {
		case http.MethodGet:
			s.handleGetState(w, r, sid)
		case http.MethodDelete:
			s.handleDeleteSession(w, r, sid)
		default:
			methodNotAllowed(w, "GET, DELETE")
		}
	case 2:
		switch parts[1] {
		case "actions":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, "POST")
				return
			}
			s.handleAction(w, r, sid)
		case "suggestions":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, "GET")
				return
			}
			s.handleSuggestions(w, r, sid)
		default:
			writeError(w, http.StatusNotFound, "not found")
		}
	case 4:
		if parts[1] != "images" {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, "GET, HEAD")
			return
		}
		s.handleImage(w, r, sid, parts[2], parts[3])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
		}
	}
	sess, err := s.createSession()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	sess.mu.Lock()
	st := sess.stateLocked(nil)
	sess.mu.Unlock()
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) handleGetState(w http.ResponseWriter, r *http.Request, sid string) {
	sess := s.getSession(sid)
	if sess == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	sess.mu.Lock()
	st := sess.stateLocked(nil)
	sess.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request, sid string) {
	if !s.deleteSession(sid) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSuggestions(w http.ResponseWriter, r *http.Request, sid string) {
	sess := s.getSession(sid)
	if sess == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	input := r.URL.Query().Get("input")
	sess.mu.Lock()
	folder := sess.folder
	sess.mu.Unlock()
	sugs := s.suggestions(folder, input)
	if sugs == nil {
		sugs = make([]suggestionJSON, 0)
	}
	writeJSON(w, http.StatusOK, suggestionsResponse{Suggestions: sugs})
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request, sid string) {
	sess := s.getSession(sid)
	if sess == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	var req actionRequest
	if !readJSON(w, r, &req) {
		return
	}

	sess.mu.Lock()
	var (
		toast  *toastJSON
		errMsg string
	)
	switch req.Action {
	case "next":
		toast = sess.navigate(1)
	case "prev":
		toast = sess.navigate(-1)
	case "first":
		toast = sess.jumpExtreme(true)
	case "last":
		toast = sess.jumpExtreme(false)
	case "random":
		toast = sess.toggleRandom()
	case "ctime":
		toast = sess.cycleCTime()
	case "rescan":
		toast = sess.rescan()
	case "rotate":
		switch req.Delta {
		case 90, -90, 180, -180:
			toast = sess.rotate(req.Delta)
		default:
			errMsg = "invalid rotation delta"
		}
	case "open":
		newFolder, selectPath, entries, err := s.openPath(sess.folder, req.Value, sess.scanSortLocked())
		if err != nil {
			errMsg = err.Error()
		} else {
			toast = sess.applyOpenLocked(newFolder, entries, selectPath)
		}
	case "image_error":
		toast = sess.imageError()
	default:
		errMsg = "invalid action"
	}
	if errMsg != "" {
		sess.mu.Unlock()
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	st := sess.stateLocked(toast)
	sess.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, errInvalidJSON.Error())
		}
		return false
	}
	return true
}
