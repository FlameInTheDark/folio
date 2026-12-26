package auth

import (
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	ory "github.com/ory/client-go"
)

func TestRequireSystemAdmin(t *testing.T) {
	app := fiber.New()
	ok := func(c fiber.Ctx) error { return c.SendString("ok") }

	app.Get("/admin",
		func(c fiber.Ctx) error {
			c.Locals(systemAdminKey, true)
			return c.Next()
		},
		RequireSystemAdmin(),
		ok,
	)
	app.Get("/member",
		func(c fiber.Ctx) error {
			c.Locals(systemAdminKey, false)
			return c.Next()
		},
		RequireSystemAdmin(),
		ok,
	)
	app.Get("/missing", RequireSystemAdmin(), ok)

	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/admin", 200, "ok"},
		{"/member", 403, `{"error":"forbidden"}`},
		{"/missing", 403, `{"error":"forbidden"}`},
	} {
		resp, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Fatalf("%s status = %d, want %d", tc.path, resp.StatusCode, tc.code)
		}
		if string(body) != tc.body {
			t.Fatalf("%s body = %q, want %q", tc.path, body, tc.body)
		}
	}
}

func TestSessionExpired(t *testing.T) {
	now := time.Now()
	issued := now.Add(-2 * time.Hour)
	session := &ory.Session{IssuedAt: &issued}
	if !sessionExpired(session, 1, now) {
		t.Fatal("expected session to be expired")
	}
	if sessionExpired(session, 4, now) {
		t.Fatal("expected session to be valid")
	}
	if sessionExpired(session, 0, now) {
		t.Fatal("zero lifetime should disable expiry enforcement")
	}
}

func TestMFAAllowedPath(t *testing.T) {
	allowed := [][2]string{
		{"GET", "/api/v1/users/me"},
		{"PATCH", "/api/v1/users/me"},
		{"GET", "/api/v1/users/me/settings"},
		{"PATCH", "/api/v1/users/me/settings"},
		{"PUT", "/api/v1/users/me/avatar"},
	}
	for _, tc := range allowed {
		if !mfaAllowedPath(tc[0], tc[1]) {
			t.Fatalf("%s %s should be allowed during MFA enrollment", tc[0], tc[1])
		}
	}
	blocked := [][2]string{
		{"GET", "/api/v1/nodes/root"},
		{"POST", "/api/v1/files/uploads"},
		{"GET", "/api/v1/admin/settings"},
		{"POST", "/api/v1/users/me/avatar"},
	}
	for _, tc := range blocked {
		if mfaAllowedPath(tc[0], tc[1]) {
			t.Fatalf("%s %s should be blocked while MFA is required", tc[0], tc[1])
		}
	}
}
