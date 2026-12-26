package webdav

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateRequestPath(t *testing.T) {
	valid := []struct {
		path string
		rel  string
	}{
		{"/dav", ""},
		{"/dav/", ""},
		{"/dav/foo.txt", "foo.txt"},
		{"/dav/Folder/File name.txt", "Folder/File name.txt"},
	}
	for _, tc := range valid {
		_, rel, err := validateRequestPath(tc.path)
		if err != nil || rel != tc.rel {
			t.Fatalf("validateRequestPath(%q) = %q, %v; want %q, nil", tc.path, rel, err, tc.rel)
		}
	}
	invalid := []string{"/", "/other", "/dav/../secret", "/dav/a/../b", "/dav//a", `/dav/a\b`, "/dav/a\x00b"}
	for _, p := range invalid {
		if _, _, err := validateRequestPath(p); err == nil {
			t.Fatalf("validateRequestPath(%q) = nil, want error", p)
		}
	}
}

func TestEncodedSlashRejected(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/dav/a%2Fb", nil)
	if err := validateEscapedRequest(req); err == nil {
		t.Fatal("encoded slash should be rejected")
	}
	ok := httptest.NewRequest(http.MethodGet, "/dav/a%20b", nil)
	if err := validateEscapedRequest(ok); err != nil {
		t.Fatalf("encoded space should be allowed: %v", err)
	}
}

func TestLockTTL(t *testing.T) {
	if got := lockTTL(0); got != time.Hour {
		t.Fatalf("zero timeout = %v, want hour", got)
	}
	if got := lockTTL(10 * time.Minute); got != 10*time.Minute {
		t.Fatalf("ten minute timeout = %v", got)
	}
	if got := lockTTL(5 * time.Hour); got != time.Hour {
		t.Fatalf("long timeout = %v, want cap of hour", got)
	}
}

func TestCredentialsTokenFormat(t *testing.T) {
	token, err := generateToken()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, "folio_dav_") || len(token) < 50 {
		t.Fatalf("unexpected token format: %q", token)
	}
	hash := hashToken(token)
	if hash != hashToken(token) || len(hash) != 64 {
		t.Fatal("hashToken should be deterministic SHA-256 hex")
	}
	if hashToken(token) == token {
		t.Fatal("token hash must not equal plaintext")
	}
}
