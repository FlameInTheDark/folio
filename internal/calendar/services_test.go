package calendar

import (
	"context"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestSlugifyAndShareRole(t *testing.T) {
	slugCases := map[string]string{
		"My Calendar!":     "my-calendar",
		"  Work  ":         "work",
		"---":              "calendar",
		"":                 "calendar",
		"A__B--C":          "a-b-c",
		"Семейный":         "calendar",
		"very.long.name_1": "very-long-name-1",
	}
	for input, want := range slugCases {
		if got := slugify(input); got != want {
			t.Errorf("slugify(%q) = %q, want %q", input, got, want)
		}
	}
	long := slugify("abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz")
	if len(long) > 48 || long[len(long)-1] == '-' {
		t.Fatalf("slugify(long) = %q (len %d)", long, len(long))
	}

	roleCases := map[string]string{
		"viewer":   "viewer",
		"read":     "viewer",
		"editor":   "editor",
		"write":    "editor",
		" VIEWER ": "viewer",
	}
	for input, want := range roleCases {
		got, ok := validShareRole(input)
		if !ok || got != want {
			t.Errorf("validShareRole(%q) = %q, %v; want %q, true", input, got, ok, want)
		}
	}
	for _, input := range []string{"", "owner", "admin", "view"} {
		if got, ok := validShareRole(input); ok || got != "" {
			t.Errorf("validShareRole(%q) = %q, %v; want empty, false", input, got, ok)
		}
	}
}

func TestRoleStringAndTimeHelpers(t *testing.T) {
	if got := roleString("owner"); got != RoleOwner {
		t.Fatalf("roleString(string) = %q", got)
	}
	if got := roleString([]byte("editor")); got != RoleEditor {
		t.Fatalf("roleString([]byte) = %q", got)
	}
	if got := roleString(123); got != RoleViewer {
		t.Fatalf("roleString(other) = %q, want viewer", got)
	}

	if ts := pgTime(nil); ts.Valid {
		t.Fatalf("pgTime(nil) = %+v, want invalid", ts)
	}
	loc := time.FixedZone("X", 3600)
	input := time.Date(2026, 1, 2, 3, 4, 5, 0, loc)
	ts := pgTime(&input)
	if !ts.Valid || ts.Time.Location() != time.UTC || ts.Time.Hour() != 2 {
		t.Fatalf("pgTime() = %+v", ts)
	}
	back := timeFromPG(ts)
	if back == nil || !back.Equal(input) {
		t.Fatalf("timeFromPG(valid) = %v, want %v", back, input)
	}
	if back := timeFromPG(pgtype.Timestamptz{}); back != nil {
		t.Fatalf("timeFromPG(invalid) = %v, want nil", back)
	}
}

func TestCalendarGenerationCache(t *testing.T) {
	ctx := context.Background()
	service := &Service{}
	if service.userVersion(ctx, 1) != 0 {
		t.Fatal("nil cache version should be 0")
	}
	service.bumpUsers(ctx, 1)
	service.SetCache(cache.NewWithClient(cachetest.NewMemory()))
	if got := service.userVersion(ctx, 7); got != 0 {
		t.Fatalf("initial user version = %d, want 0", got)
	}
	service.bumpUsers(ctx, 0, -1, 7, 7)
	if got := service.userVersion(ctx, 7); got != 1 {
		t.Fatalf("user version after duplicate bump = %d, want 1", got)
	}
	service.bumpUsers(ctx, 7)
	if got := service.userVersion(ctx, 7); got != 2 {
		t.Fatalf("user version after second bump = %d, want 2", got)
	}
	var nilService *Service
	nilService.SetCache(nil)
}
