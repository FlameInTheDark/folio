package pgconv

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestTimestamptzAndTimePtr(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ts := Timestamptz(now)
	if !ts.Valid || !ts.Time.Equal(now) {
		t.Fatalf("Timestamptz() = %+v", ts)
	}
	ptr := TimePtr(ts)
	if ptr == nil || !ptr.Equal(now) {
		t.Fatalf("TimePtr(valid) = %v", ptr)
	}
	if ptr := TimePtr(pgtype.Timestamptz{}); ptr != nil {
		t.Fatalf("TimePtr(invalid) = %v, want nil", ptr)
	}
}

func TestIsUniqueViolation(t *testing.T) {
	if IsUniqueViolation(nil) {
		t.Fatal("nil error should not be a unique violation")
	}
	if IsUniqueViolation(errors.New("boom")) {
		t.Fatal("plain error should not be a unique violation")
	}
	unique := &pgconn.PgError{Code: "23505"}
	if !IsUniqueViolation(unique) {
		t.Fatal("23505 should be a unique violation")
	}
	if !IsUniqueViolation(fmt.Errorf("wrapped: %w", unique)) {
		t.Fatal("wrapped 23505 should be a unique violation")
	}
	if IsUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatal("23503 should not be a unique violation")
	}
}
