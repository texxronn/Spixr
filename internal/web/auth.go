package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	authCookieName   = "spixr_auth"
	authCookieMaxAge = 2592000
	maxRequestBody   = 64 << 10
)

func randomToken(nbytes int) (string, error) {
	b := make([]byte, nbytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func generateOneTimeToken() (token string, hash [32]byte, err error) {
	token, err = randomToken(32)
	if err != nil {
		return "", [32]byte{}, err
	}
	hash = sha256.Sum256([]byte(token))
	return token, hash, nil
}

// effectiveHTTPS reports whether the request should be treated as HTTPS for
// cookie Secure attributes. X-Forwarded-Proto is trusted only from loopback
// peers.
func effectiveHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return false
	}
	return peerIsLoopback(r.RemoteAddr)
}

func peerIsLoopback(remoteAddr string) bool {
	if remoteAddr == "" {
		return false
	}
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) authorized(r *http.Request) bool {
	if !s.tokenMode {
		return true
	}
	c, err := r.Cookie(authCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	s.authMu.Lock()
	_, ok := s.authCookies[c.Value]
	s.authMu.Unlock()
	return ok
}

// checkJSONRequest enforces the JSON Content-Type and same-origin rules for
// POST /api/* requests.
func checkJSONRequest(w http.ResponseWriter, r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		origin := origins[0]
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
			writeError(w, http.StatusForbidden, "cross-origin request denied")
			return false
		}
	}
	return true
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if !checkJSONRequest(w, r) {
		return
	}
	if !s.tokenMode {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	submitted := sha256.Sum256([]byte(req.Token))

	s.authMu.Lock()
	matched := subtle.ConstantTimeCompare(submitted[:], s.tokenHash[:]) == 1
	if !matched || s.tokenUsed {
		s.authMu.Unlock()
		writeError(w, http.StatusUnauthorized, "invalid or already used link")
		return
	}
	cookieValue, err := randomToken(32)
	if err != nil {
		s.authMu.Unlock()
		writeError(w, http.StatusInternalServerError, "could not create session cookie")
		return
	}
	s.tokenUsed = true
	s.authCookies[cookieValue] = struct{}{}
	s.authMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    cookieValue,
		Path:     "/",
		MaxAge:   authCookieMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   effectiveHTTPS(r),
	})
	w.WriteHeader(http.StatusNoContent)
}

var errInvalidJSON = errors.New("invalid JSON body")
