package auth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
	"github.com/gofiber/fiber/v3"
	ory "github.com/ory/client-go"
)

func requestThrough(t *testing.T, app *fiber.App, method, path string, headers map[string]string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestPublicAndShareLinkRequestDetection(t *testing.T) {
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		switch {
		case IsShareLinkRequest(c):
			c.Set("X-Kind", "public-share")
		case IsPublicRequest(c):
			c.Set("X-Kind", "public")
		default:
			c.Set("X-Kind", "protected")
		}
		return c.SendString("ok")
	})

	cases := []struct {
		method string
		path   string
		want   string
	}{
		{"GET", "/api/v1/instance", "public"},
		{"HEAD", "/api/v1/instance/", "public"},
		{"GET", "/api/v1/auth/invitations/token", "public"},
		{"GET", "/api/v1/share-links/token", "public-share"},
		{"HEAD", "/api/v1/share-links/token/", "public-share"},
		{"POST", "/api/v1/share-links/token", "protected"},
		{"POST", "/api/v1/instance", "protected"},
		{"GET", "/api/v1/users/me", "protected"},
		{"OPTIONS", "/api/v1/users/me", "public"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.path, err)
		}
		kind := resp.Header.Get("X-Kind")
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || kind != tc.want {
			t.Errorf("%s %s = %d %q, want 200 %q", tc.method, tc.path, resp.StatusCode, kind, tc.want)
		}
	}
}

func TestCredentialCacheKey(t *testing.T) {
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		return c.SendString(credentialCacheKey(c))
	})

	code, body := requestThrough(t, app, "GET", "/", map[string]string{"Authorization": "Bearer token-1", "Cookie": "sid=abc"})
	if code != 200 || body != cache.HashString("bearer", "token-1") {
		t.Fatalf("bearer key = %q (%d)", body, code)
	}
	code, body = requestThrough(t, app, "GET", "/", map[string]string{"Cookie": "sid=abc"})
	if code != 200 || body != cache.HashString("cookie", "sid=abc") {
		t.Fatalf("cookie key = %q (%d)", body, code)
	}
	code, body = requestThrough(t, app, "GET", "/", map[string]string{"Authorization": "Bearer "})
	if code != 200 || body != "" {
		t.Fatalf("empty bearer key = %q (%d)", body, code)
	}
	code, body = requestThrough(t, app, "GET", "/", nil)
	if code != 200 || body != "" {
		t.Fatalf("missing credential key = %q (%d)", body, code)
	}
}

func TestAuthContextCacheKeyUsesVersion(t *testing.T) {
	ctx := context.Background()
	if got := authContextCacheKey(ctx, nil, "cred"); got != "auth:ctx:0:cred" {
		t.Fatalf("nil cache key = %q", got)
	}
	cacheStore := cache.NewWithClient(cachetest.NewMemory())
	if got := authContextCacheKey(ctx, cacheStore, "cred"); got != "auth:ctx:0:cred" {
		t.Fatalf("initial key = %q", got)
	}
	cacheStore.Bump(ctx, cache.AuthGlobalVersionKey)
	if got := authContextCacheKey(ctx, cacheStore, "cred"); got != "auth:ctx:1:cred" {
		t.Fatalf("bumped key = %q", got)
	}
}

func TestApplyCachedAuthSetsLocals(t *testing.T) {
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		applyCachedAuth(c, cachedAuthContext{UserID: 42, SystemAdmin: true, MFARequired: true})
		if UserIDFrom(c) != 42 || !IsSystemAdminFrom(c) || !MFARequiredFrom(c) {
			return c.Status(500).SendString("locals missing")
		}
		if !fiber.Locals[bool](c, authResolvedKey) {
			return c.Status(500).SendString("not resolved")
		}
		return c.SendString("ok")
	})
	if code, body := requestThrough(t, app, "GET", "/", nil); code != 200 || body != "ok" {
		t.Fatalf("applyCachedAuth route = %d %q", code, body)
	}
}

func TestCachedAuthFromHonorsVersionAndErrors(t *testing.T) {
	ctx := context.Background()
	cacheStore := cache.NewWithClient(cachetest.NewMemory())
	credentialKey := cache.HashString("bearer", "token")
	cacheStore.SetJSON(ctx, "auth:ctx:0:"+credentialKey, cachedAuthContext{UserID: 7, SystemAdmin: true, MFARequired: false}, time.Minute)

	app := fiber.New()
	var got cachedAuthContext
	var ok bool
	app.Use(func(c fiber.Ctx) error {
		got, ok = cachedAuthFrom(c, cacheStore)
		return c.SendString("done")
	})
	headers := map[string]string{"Authorization": "Bearer token"}

	requestThrough(t, app, "GET", "/", headers)
	if !ok || got.UserID != 7 || !got.SystemAdmin {
		t.Fatalf("cachedAuthFrom() = %+v, %v", got, ok)
	}

	cacheStore.Bump(ctx, cache.AuthGlobalVersionKey)
	requestThrough(t, app, "GET", "/", headers)
	if ok {
		t.Fatalf("cachedAuthFrom() after version bump = %+v, %v; want miss", got, ok)
	}

	cacheStore.SetJSON(ctx, "auth:ctx:1:"+credentialKey, cachedAuthContext{UserID: 0}, time.Minute)
	requestThrough(t, app, "GET", "/", headers)
	if ok {
		t.Fatalf("zero user id should not be accepted: %+v, %v", got, ok)
	}

	cacheStore.SetJSON(ctx, "auth:ctx:1:"+credentialKey, cachedAuthContext{UserID: 9}, time.Minute)
	requestThrough(t, app, "GET", "/", nil)
	if ok {
		t.Fatal("request without credentials should not hit cache")
	}
	appNil := fiber.New()
	appNil.Use(func(c fiber.Ctx) error {
		got, ok = cachedAuthFrom(c, nil)
		return c.SendString("done")
	})
	requestThrough(t, appNil, "GET", "/", headers)
	if ok {
		t.Fatalf("nil cache returned %+v, %v", got, ok)
	}
}

func TestRequireSessionUsesCachedAuthAndAllowsPublicRequests(t *testing.T) {
	ctx := context.Background()
	cacheStore := cache.NewWithClient(cachetest.NewMemory())
	credentialKey := cache.HashString("bearer", "token")
	cacheStore.SetJSON(ctx, "auth:ctx:0:"+credentialKey, cachedAuthContext{UserID: 55, SystemAdmin: false}, time.Minute)

	app := fiber.New()
	app.Get("/api/v1/protected", RequireSession(nil, cacheStore), func(c fiber.Ctx) error {
		if UserIDFrom(c) != 55 {
			return c.Status(500).SendString("missing user")
		}
		return c.SendString("ok")
	})
	app.Get("/api/v1/instance", RequireSession(nil, nil), func(c fiber.Ctx) error {
		return c.SendString("public")
	})

	if code, body := requestThrough(t, app, "GET", "/api/v1/protected", map[string]string{"Authorization": "Bearer token"}); code != 200 || body != "ok" {
		t.Fatalf("protected cached request = %d %q", code, body)
	}
	if code, body := requestThrough(t, app, "GET", "/api/v1/instance", nil); code != 200 || body != "public" {
		t.Fatalf("public request = %d %q", code, body)
	}
}

func TestRequireMFA(t *testing.T) {
	app := fiber.New()
	app.Get("/api/v1/users/me", func(c fiber.Ctx) error {
		c.Locals(mfaRequiredKey, true)
		return c.Next()
	}, RequireMFA(), func(c fiber.Ctx) error { return c.SendString("allowed") })
	app.Get("/api/v1/nodes/root", func(c fiber.Ctx) error {
		c.Locals(mfaRequiredKey, true)
		return c.Next()
	}, RequireMFA(), func(c fiber.Ctx) error { return c.SendString("allowed") })
	app.Get("/api/v1/instance", RequireMFA(), func(c fiber.Ctx) error { return c.SendString("public") })

	if code, body := requestThrough(t, app, "GET", "/api/v1/users/me", nil); code != 200 || body != "allowed" {
		t.Fatalf("MFA-allowed path = %d %q", code, body)
	}
	if code, body := requestThrough(t, app, "GET", "/api/v1/nodes/root", nil); code != 403 || body != `{"error":"mfa_required"}` {
		t.Fatalf("MFA-blocked path = %d %q", code, body)
	}
	if code, body := requestThrough(t, app, "GET", "/api/v1/instance", nil); code != 200 || body != "public" {
		t.Fatalf("MFA public path = %d %q", code, body)
	}
}

func TestSessionHasAAL2AndExpiryFallback(t *testing.T) {
	if sessionHasAAL2(nil) {
		t.Fatal("nil session should not have AAL2")
	}
	if sessionHasAAL2(&ory.Session{}) {
		t.Fatal("session without AAL should not have AAL2")
	}
	aal1 := ory.AUTHENTICATORASSURANCELEVEL_AAL1
	aal2 := ory.AUTHENTICATORASSURANCELEVEL_AAL2
	aal3 := ory.AUTHENTICATORASSURANCELEVEL_AAL3
	if sessionHasAAL2(&ory.Session{AuthenticatorAssuranceLevel: &aal1}) {
		t.Fatal("AAL1 should not satisfy AAL2")
	}
	if !sessionHasAAL2(&ory.Session{AuthenticatorAssuranceLevel: &aal2}) || !sessionHasAAL2(&ory.Session{AuthenticatorAssuranceLevel: &aal3}) {
		t.Fatal("AAL2/AAL3 should satisfy MFA check")
	}

	now := time.Now()
	old := now.Add(-3 * time.Hour)
	if !sessionExpired(&ory.Session{AuthenticatedAt: &old}, 1, now) {
		t.Fatal("old AuthenticatedAt should expire")
	}
	if sessionExpired(&ory.Session{}, 1, now) {
		t.Fatal("session without timestamps should not be considered expired")
	}
	if sessionExpired(nil, 1, now) {
		t.Fatal("nil session should not be expired")
	}
}
