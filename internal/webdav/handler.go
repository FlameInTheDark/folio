package webdav

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5/pgxpool"
	dav "github.com/migadu/go-webdav"
)

type requestInfo struct {
	UserID        int64
	Email         string
	ReadOnly      bool
	ContentType   string
	ContentLength int64
	TreePath      string // "" for root, otherwise "a/b"
}

type infoKey struct{}

func withRequestInfo(ctx context.Context, info requestInfo) context.Context {
	return context.WithValue(ctx, infoKey{}, info)
}

func requestInfoFrom(ctx context.Context) requestInfo {
	info, _ := ctx.Value(infoKey{}).(requestInfo)
	return info
}

type Handler struct {
	pool    *pgxpool.Pool
	admin   *adminservice.Service
	drive   *drive.Service
	creds   *CredentialStore
	id      *snowflake.Node
	limiter *loginLimiter
}

func NewHandler(pool *pgxpool.Pool, driveSvc *drive.Service, adminService *adminservice.Service, id *snowflake.Node) *Handler {
	return &Handler{
		pool:    pool,
		admin:   adminService,
		drive:   driveSvc,
		creds:   NewCredentialStore(pool, id),
		id:      id,
		limiter: newLoginLimiter(),
	}
}

func (h *Handler) Credentials() *CredentialStore { return h.creds }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := validateEscapedRequest(r); err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	w.Header().Set("MS-Author-Via", "DAV")

	if h.admin == nil {
		http.Error(w, "WebDAV is disabled", http.StatusNotFound)
		return
	}
	settings, err := h.admin.GetSettings(r.Context())
	if err != nil || !settings.WebDAV.Enabled {
		http.Error(w, "WebDAV is disabled", http.StatusNotFound)
		return
	}

	email, password, ok := r.BasicAuth()
	ip := clientIP(r)
	limitKey := ip + "|" + strings.ToLower(strings.TrimSpace(email))
	if !ok {
		writeUnauthorized(w)
		return
	}
	principal, err := h.creds.Authenticate(r.Context(), email, password)
	if err != nil {
		h.limiter.fail(limitKey)
		if h.limiter.blocked(limitKey) {
			w.Header().Set("Retry-After", "300")
			http.Error(w, "too many attempts", http.StatusTooManyRequests)
			return
		}
		writeUnauthorized(w)
		return
	}
	h.limiter.reset(limitKey)

	cleanPath, rel, err := validateRequestPath(r.URL.Path)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Destination") != "" {
		if err := validateDestination(r); err != nil {
			http.Error(w, "invalid destination", http.StatusBadRequest)
			return
		}
	}
	if principal.ReadOnly && !isSafeMethod(r.Method) {
		http.Error(w, "read-only WebDAV credential", http.StatusForbidden)
		return
	}
	_ = cleanPath
	info := requestInfo{
		UserID:        principal.UserID,
		Email:         principal.Email,
		ReadOnly:      principal.ReadOnly,
		ContentType:   r.Header.Get("Content-Type"),
		ContentLength: r.ContentLength,
		TreePath:      rel,
	}
	ctx := withRequestInfo(r.Context(), info)
	davHandler := &dav.Handler{
		FileSystem: &fileSystem{drive: h.drive, pool: h.pool},
		LockSystem: &lockSystem{pool: h.pool, drive: h.drive, id: h.id},
	}
	if r.Method == "PROPFIND" {
		buffered := newBufferedResponse()
		davHandler.ServeHTTP(buffered, r.WithContext(ctx))
		body := buffered.body.Bytes()
		if buffered.status == http.StatusMultiStatus {
			body = h.enhancePropfind(ctx, principal.UserID, body)
		}
		dst := w.Header()
		for key, values := range buffered.header {
			if strings.EqualFold(key, "Content-Length") || strings.EqualFold(key, "Transfer-Encoding") {
				continue
			}
			dst[key] = append([]string(nil), values...)
		}
		dst.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(buffered.status)
		_, _ = w.Write(body)
		return
	}
	davHandler.ServeHTTP(w, r.WithContext(ctx))
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
		return true
	default:
		return false
	}
}

func clientIP(r *http.Request) string {
	// Caddy appends the actual peer address to X-Forwarded-For. The rightmost
	// entry is therefore the client address, not a value supplied by the client.
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		if candidate := strings.TrimSpace(parts[len(parts)-1]); candidate != "" {
			if host, _, err := net.SplitHostPort(candidate); err == nil {
				return host
			}
			return candidate
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// validateRequestPath normalizes a decoded /dav request path and rejects
// traversal attempts, encoded separators, and control characters.
func validateRequestPath(rawPath string) (string, string, error) {
	if rawPath == "" || !strings.HasPrefix(rawPath, "/dav") {
		return "", "", errors.New("not a dav path")
	}
	if rawPath != "/dav" && !strings.HasPrefix(rawPath, "/dav/") {
		return "", "", errors.New("not a dav path")
	}
	if strings.ContainsAny(rawPath, "\\\x00") {
		return "", "", errors.New("invalid path")
	}
	trimmed := strings.TrimSuffix(rawPath, "/")
	if trimmed == "" {
		trimmed = "/"
	}
	parts := strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.Contains(part, "\x00") {
			return "", "", errors.New("invalid path segment")
		}
		for _, r := range part {
			if r < 0x20 || r == 0x7f {
				return "", "", errors.New("invalid path segment")
			}
		}
	}
	clean := path.Clean(rawPath)
	if clean != "/dav" && !strings.HasPrefix(clean, "/dav/") {
		return "", "", errors.New("path escaped dav root")
	}
	rel := ""
	if clean != "/dav" {
		rel = strings.TrimPrefix(clean, "/dav/")
	}
	return clean, rel, nil
}

func validateDestination(r *http.Request) error {
	raw := strings.TrimSpace(r.Header.Get("Destination"))
	if raw == "" {
		return nil
	}
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%00") {
		return errors.New("invalid destination")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Host != "" && !strings.EqualFold(u.Host, r.Host) {
		return errors.New("cross-host destination")
	}
	if u.Path == "" {
		return errors.New("empty destination")
	}
	_, _, err = validateRequestPath(u.Path)
	return err
}

// decodeEscapedPath returns the original escaped path so callers can reject
// encoded slashes before Go decodes them into path separators.
func validateEscapedRequest(r *http.Request) error {
	escaped := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(escaped, "%00") {
		return errors.New("encoded separator in path")
	}
	return nil
}

// davPathToRel maps a full /dav path (possibly with trailing slash) to a clean
// relative tree path. It returns an error for anything outside /dav.
func davPathToRel(full string) (string, string, error) {
	if full == "" {
		full = "/dav"
	}
	if !strings.HasPrefix(full, "/dav") {
		return "", "", httpError(http.StatusNotFound, "not found")
	}
	clean := path.Clean(full)
	if clean != "/dav" && !strings.HasPrefix(clean, "/dav/") {
		return "", "", httpError(http.StatusNotFound, "not found")
	}
	rel := ""
	if clean != "/dav" {
		rel = strings.TrimPrefix(clean, "/dav/")
	}
	if _, err := drive.SplitTreePath(rel); err != nil {
		return "", "", err
	}
	return clean, rel, nil
}

func httpError(status int, message string) error {
	return &drive.Error{Status: status, Message: message}
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]limiterEntry
}

type limiterEntry struct {
	count int
	reset time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: make(map[string]limiterEntry)}
}

func (l *loginLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return false
	}
	if time.Now().After(e.reset) {
		delete(l.entries, key)
		return false
	}
	return e.count >= 10
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.entries) > 5000 {
		for k, e := range l.entries {
			if now.After(e.reset) {
				delete(l.entries, k)
			}
		}
	}
	e := l.entries[key]
	if e.reset.IsZero() || now.After(e.reset) {
		e = limiterEntry{reset: now.Add(5 * time.Minute)}
	}
	e.count++
	l.entries[key] = e
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}
