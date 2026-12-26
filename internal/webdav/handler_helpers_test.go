package webdav

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestCredentialFromRowAndSetCache(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	lastUsed := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	credential := credentialFromRow(7, "laptop", true, pgtype.Timestamptz{Time: created, Valid: true}, pgtype.Timestamptz{Time: lastUsed, Valid: true})
	if credential.ID != 7 || credential.Label != "laptop" || !credential.ReadOnly || !credential.CreatedAt.Equal(created) {
		t.Fatalf("credentialFromRow() = %+v", credential)
	}
	if credential.LastUsedAt == nil || !credential.LastUsedAt.Equal(lastUsed) {
		t.Fatalf("LastUsedAt = %v, want %v", credential.LastUsedAt, lastUsed)
	}
	withoutLastUsed := credentialFromRow(8, "phone", false, pgtype.Timestamptz{Time: created, Valid: true}, pgtype.Timestamptz{})
	if withoutLastUsed.LastUsedAt != nil {
		t.Fatalf("invalid last_used_at should be nil: %+v", withoutLastUsed)
	}
	var nilStore *CredentialStore
	nilStore.SetCache(nil)
	(&CredentialStore{}).SetCache(nil)
}

func TestValidateDestination(t *testing.T) {
	newReq := func(destination string) *http.Request {
		req := httptest.NewRequest(http.MethodPut, "/dav/a.txt", nil)
		req.Host = "folio.example"
		if destination != "" {
			req.Header.Set("Destination", destination)
		}
		return req
	}

	for _, destination := range []string{
		"",
		"/dav/b.txt",
		"http://folio.example/dav/folder/b.txt",
		"http://FOLIO.example/dav/b.txt",
		"https://folio.example/dav/",
	} {
		if err := validateDestination(newReq(destination)); err != nil {
			t.Errorf("validateDestination(%q) = %v, want nil", destination, err)
		}
	}
	for _, destination := range []string{
		"http://other.example/dav/b.txt",
		"http://folio.example/dav/a%2Fb",
		"http://folio.example/dav/a%5cb",
		"http://folio.example/dav/a%00b",
		"http://folio.example/other/b.txt",
		"http://folio.example",
		"://bad",
	} {
		if err := validateDestination(newReq(destination)); err == nil {
			t.Errorf("validateDestination(%q) = nil, want error", destination)
		}
	}
}

func TestDavPathToRel(t *testing.T) {
	valid := []struct {
		full string
		path string
		rel  string
	}{
		{"", "/dav", ""},
		{"/dav", "/dav", ""},
		{"/dav/", "/dav", ""},
		{"/dav/foo/bar/", "/dav/foo/bar", "foo/bar"},
		{"/dav/a/../b", "/dav/b", "b"},
	}
	for _, tc := range valid {
		path, rel, err := davPathToRel(tc.full)
		if err != nil || path != tc.path || rel != tc.rel {
			t.Errorf("davPathToRel(%q) = %q, %q, %v; want %q, %q, nil", tc.full, path, rel, err, tc.path, tc.rel)
		}
	}
	for _, full := range []string{"/other", "/dav/..", "/dav/a\\b", "/dav/bad\x00name"} {
		if _, _, err := davPathToRel(full); err == nil {
			t.Errorf("davPathToRel(%q) = nil error, want error", full)
		}
	}
}

func TestCanonicalDavPath(t *testing.T) {
	cases := []struct {
		rel   string
		isDir bool
		want  string
	}{
		{"", true, "/dav/"},
		{"", false, "/dav/"},
		{"docs", true, "/dav/docs/"},
		{"docs/readme.md", false, "/dav/docs/readme.md"},
	}
	for _, tc := range cases {
		if got := canonicalDavPath(tc.rel, tc.isDir); got != tc.want {
			t.Errorf("canonicalDavPath(%q, %v) = %q, want %q", tc.rel, tc.isDir, got, tc.want)
		}
	}
}

func TestIsSafeMethodAndClientIP(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND"} {
		if !isSafeMethod(method) {
			t.Errorf("isSafeMethod(%q) = false, want true", method)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodPost, http.MethodDelete, "PROPPATCH", "MKCOL"} {
		if isSafeMethod(method) {
			t.Errorf("isSafeMethod(%q) = true, want false", method)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/dav/", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	if got := clientIP(req); got != "192.0.2.10" {
		t.Fatalf("clientIP(remote) = %q", got)
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.5, 198.51.100.7:443")
	if got := clientIP(req); got != "198.51.100.7" {
		t.Fatalf("clientIP(forwarded) = %q", got)
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.5, ")
	if got := clientIP(req); got != "192.0.2.10" {
		t.Fatalf("clientIP(empty forwarded) = %q", got)
	}
	req.RemoteAddr = "192.0.2.99"
	req.Header.Del("X-Forwarded-For")
	if got := clientIP(req); got != "192.0.2.99" {
		t.Fatalf("clientIP(no port) = %q", got)
	}
}

func TestLoginLimiter(t *testing.T) {
	limiter := newLoginLimiter()
	if limiter.blocked("client") {
		t.Fatal("fresh limiter should not block")
	}
	for i := 0; i < 9; i++ {
		limiter.fail("client")
	}
	if limiter.blocked("client") {
		t.Fatal("nine failures should not block")
	}
	limiter.fail("client")
	if !limiter.blocked("client") {
		t.Fatal("ten failures should block")
	}
	if limiter.blocked("other") {
		t.Fatal("blocked client must not block other clients")
	}
	limiter.reset("client")
	if limiter.blocked("client") {
		t.Fatal("reset should clear block")
	}

	limiter.fail("expired")
	entry := limiter.entries["expired"]
	entry.count = 10
	entry.reset = time.Now().Add(-time.Minute)
	limiter.entries["expired"] = entry
	if limiter.blocked("expired") {
		t.Fatal("expired entry should not block")
	}
	if _, exists := limiter.entries["expired"]; exists {
		t.Fatal("expired entry should be removed")
	}

	limiter.fail("restart")
	entry = limiter.entries["restart"]
	entry.count = 10
	entry.reset = time.Now().Add(-time.Minute)
	limiter.entries["restart"] = entry
	limiter.fail("restart")
	if got := limiter.entries["restart"].count; got != 1 {
		t.Fatalf("failure after expiry count = %d, want 1", got)
	}
}
