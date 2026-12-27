package api

import (
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestPathID(t *testing.T) {
	app := fiber.New()
	app.Get("/items/:id", func(c fiber.Ctx) error {
		id, err := PathID(c, "id")
		if err != nil {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		return c.SendString(strconv.FormatInt(id, 10))
	})

	for _, tc := range []struct {
		path string
		code int
	}{
		{"/items/42", 200},
		{"/items/0", 400},
		{"/items/-1", 400},
		{"/items/abc", 400},
	} {
		resp, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Fatalf("%s status = %d, want %d", tc.path, resp.StatusCode, tc.code)
		}
	}
}

func TestOptionalInt64(t *testing.T) {
	if got, err := OptionalInt64(""); got != nil || err != nil {
		t.Fatalf("OptionalInt64(empty) = %v, %v", got, err)
	}
	got, err := OptionalInt64(" 42 ")
	if err != nil || got == nil || *got != 42 {
		t.Fatalf("OptionalInt64(42) = %v, %v", got, err)
	}
	for _, raw := range []string{"0", "-3", "abc"} {
		if _, err := OptionalInt64(raw); err == nil {
			t.Errorf("OptionalInt64(%q) = nil error, want error", raw)
		}
	}
}

func TestQueryInt(t *testing.T) {
	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error {
		n, err := QueryInt(c, "limit", 20)
		if err != nil {
			return c.SendStatus(fiber.StatusBadRequest)
		}
		return c.SendString(strconv.Itoa(n))
	})
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/", 200},
		{"/?limit=5", 200},
		{"/?limit=abc", 400},
	} {
		resp, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Fatalf("%s status = %d, want %d", tc.path, resp.StatusCode, tc.code)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	type cursor struct {
		Name string `json:"n"`
		ID   int64  `json:"i"`
	}
	original := cursor{Name: "report.pdf", ID: 99}
	encoded := EncodeCursor(original)
	if encoded == "" {
		t.Fatal("EncodeCursor() returned empty string")
	}
	var decoded cursor
	if err := DecodeCursor(encoded, &decoded); err != nil {
		t.Fatalf("DecodeCursor() error = %v", err)
	}
	if decoded != original {
		t.Fatalf("DecodeCursor() = %+v, want %+v", decoded, original)
	}
	if err := DecodeCursor("not-base64!", &decoded); err == nil {
		t.Fatal("invalid base64 cursor should fail")
	}
	if err := DecodeCursor("bm90LWpzb24", &decoded); err == nil {
		t.Fatal("invalid JSON cursor should fail")
	}
}
