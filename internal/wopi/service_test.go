package wopi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokenRoundTripAndValidation(t *testing.T) {
	svc := NewService(Config{
		EditorInternalURL: "http://editor:9980",
		EditorPublicURL:   "http://localhost:9980",
		BaseURL:           "http://backend:8080",
		TokenSecret:       "test-secret",
		TokenTTL:          time.Hour,
		PublicURL:         "http://localhost:3000",
	})
	if !svc.Enabled() {
		t.Fatal("expected service to be enabled")
	}
	token, ttl, err := svc.GenerateToken(42, 1001, "edit")
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if ttl <= time.Now().UnixMilli() {
		t.Fatalf("token ttl should be in the future: %d", ttl)
	}
	claims, err := svc.ValidateToken(token, 1001)
	if err != nil {
		t.Fatalf("validate token: %v", err)
	}
	if claims.UserID != 42 || claims.NodeID != 1001 || claims.Mode != "edit" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if _, err := svc.ValidateToken(token, 9999); err == nil {
		t.Fatal("expected wrong file token to fail")
	}
	if _, err := svc.ValidateToken(token+"x", 1001); err == nil {
		t.Fatal("expected tampered token to fail")
	}
}

func TestDisabledAndExpiredTokens(t *testing.T) {
	disabled := NewService(Config{})
	if disabled.Enabled() {
		t.Fatal("service should be disabled without editor URLs")
	}
	if _, _, err := disabled.GenerateToken(1, 2, "view"); err == nil {
		t.Fatal("disabled service should reject token generation")
	}
	svc := NewService(Config{
		EditorInternalURL: "http://editor:9980",
		EditorPublicURL:   "http://localhost:9980",
		BaseURL:           "http://backend:8080",
		TokenSecret:       "secret",
		TokenTTL:          time.Millisecond,
	})
	token, _, err := svc.GenerateToken(1, 2, "view")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := svc.ValidateToken(token, 2); err == nil {
		t.Fatal("expected expired token to fail")
	}
}

func TestDiscoveryOpenTarget(t *testing.T) {
	discovery := `<?xml version="1.0"?><wopi-discovery><net-zone name="external-http"><app name="application/vnd.openxmlformats-officedocument.wordprocessingml.document"><action ext="docx" name="edit" urlsrc="http://editor:9980/browser/cool.html?WOPISrc="/><action ext="docx" name="view" urlsrc="http://editor:9980/browser/cool.html?WOPISrc="/></app></net-zone></wopi-discovery>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hosting/discovery" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(discovery))
	}))
	defer server.Close()
	svc := NewService(Config{
		EditorInternalURL: server.URL,
		EditorPublicURL:   "http://public-editor:9980",
		BaseURL:           "http://backend:8080",
		TokenSecret:       "secret",
		TokenTTL:          time.Hour,
	})
	target, err := svc.OpenTarget(context.Background(), "docx", "edit", 1234)
	if err != nil {
		t.Fatalf("open target: %v", err)
	}
	if !strings.HasPrefix(target, "http://public-editor:9980/browser/cool.html?") {
		t.Fatalf("unexpected target host: %s", target)
	}
	if !strings.Contains(target, "WOPISrc=http%3A%2F%2Fbackend%3A8080%2Fwopi%2Ffiles%2F1234") {
		t.Fatalf("missing WOPISrc in target: %s", target)
	}
	if _, err := svc.OpenTarget(context.Background(), "txt", "edit", 1234); err == nil {
		t.Fatal("expected unsupported extension to fail")
	}
}
