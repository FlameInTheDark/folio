package storage

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
)

type fakePresignStorage struct {
	Storage
	calls      int
	lastKey    string
	lastMime   string
	lastInline bool
	url        string
	err        error
}

func (s *fakePresignStorage) PresignGet(_ context.Context, key, mimeType string, inline bool) (string, error) {
	s.calls++
	s.lastKey = key
	s.lastMime = mimeType
	s.lastInline = inline
	if s.err != nil {
		return "", s.err
	}
	return s.url, nil
}

func TestPresignGetCachedWithoutCache(t *testing.T) {
	store := &fakePresignStorage{url: "https://example.test/file"}
	before := time.Now()
	url, expiresAt, err := PresignGetCached(context.Background(), nil, store, "key", "text/plain", true)
	if err != nil {
		t.Fatalf("PresignGetCached() error = %v", err)
	}
	if url != store.url || store.calls != 1 {
		t.Fatalf("url = %q calls = %d", url, store.calls)
	}
	if !store.lastInline || store.lastKey != "key" || store.lastMime != "text/plain" {
		t.Fatalf("unexpected store arguments: %+v", store)
	}
	if expiresAt.Before(before.Add(30*time.Minute-time.Second)) || expiresAt.After(time.Now().Add(30*time.Minute+time.Second)) {
		t.Fatalf("expiresAt = %v, want about 30m from now", expiresAt)
	}
	if _, _, err := PresignGetCached(context.Background(), nil, store, "key", "text/plain", true); err != nil {
		t.Fatalf("second PresignGetCached() error = %v", err)
	}
	if store.calls != 2 {
		t.Fatalf("without cache store calls = %d, want 2", store.calls)
	}
}

func TestPresignGetCachedReusesAndInvalidatesEntries(t *testing.T) {
	ctx := context.Background()
	store := &fakePresignStorage{url: "https://example.test/cached"}
	cacheStore := cache.NewWithClient(cachetest.NewMemory())

	firstURL, firstExpiry, err := PresignGetCached(ctx, cacheStore, store, "object", "text/plain", false)
	if err != nil {
		t.Fatalf("first PresignGetCached() error = %v", err)
	}
	secondURL, secondExpiry, err := PresignGetCached(ctx, cacheStore, store, "object", "text/plain", false)
	if err != nil {
		t.Fatalf("second PresignGetCached() error = %v", err)
	}
	if store.calls != 1 {
		t.Fatalf("store calls = %d, want 1", store.calls)
	}
	if firstURL != secondURL || !firstExpiry.Equal(secondExpiry) {
		t.Fatalf("cached result changed: %q %v vs %q %v", firstURL, firstExpiry, secondURL, secondExpiry)
	}

	// Different input parameters must not collide with the cached entry.
	if _, _, err := PresignGetCached(ctx, cacheStore, store, "object", "text/plain", true); err != nil {
		t.Fatalf("inline PresignGetCached() error = %v", err)
	}
	if _, _, err := PresignGetCached(ctx, cacheStore, store, "object", "image/png", false); err != nil {
		t.Fatalf("different mime PresignGetCached() error = %v", err)
	}
	if store.calls != 3 {
		t.Fatalf("store calls after distinct keys = %d, want 3", store.calls)
	}

	// Entries that are too close to expiry must be refreshed.
	key := "presign:get:" + cache.HashString("stale", "text/plain", strconv.FormatBool(false))
	cacheStore.SetJSON(ctx, key, cachedPresign{URL: "https://example.test/stale", ExpiresAt: time.Now().Add(presignMinRemaining / 2)}, time.Minute)
	store.url = "https://example.test/fresh"
	url, _, err := PresignGetCached(ctx, cacheStore, store, "stale", "text/plain", false)
	if err != nil {
		t.Fatalf("stale PresignGetCached() error = %v", err)
	}
	if url != "https://example.test/fresh" || store.calls != 4 {
		t.Fatalf("stale entry was used: url = %q calls = %d", url, store.calls)
	}
	url, _, err = PresignGetCached(ctx, cacheStore, store, "stale", "text/plain", false)
	if err != nil || url != "https://example.test/fresh" || store.calls != 4 {
		t.Fatalf("refreshed entry was not cached: url = %q calls = %d err = %v", url, store.calls, err)
	}
}

func TestPresignGetCachedPropagatesErrors(t *testing.T) {
	ctx := context.Background()
	storeErr := errors.New("signing failed")
	store := &fakePresignStorage{err: storeErr}

	if _, _, err := PresignGetCached(ctx, nil, store, "key", "text/plain", false); !errors.Is(err, storeErr) {
		t.Fatalf("uncached error = %v, want %v", err, storeErr)
	}
	cacheStore := cache.NewWithClient(cachetest.NewMemory())
	for range 2 {
		if _, _, err := PresignGetCached(ctx, cacheStore, store, "key", "text/plain", false); !errors.Is(err, storeErr) {
			t.Fatalf("cached error = %v, want %v", err, storeErr)
		}
	}
	if store.calls != 3 {
		t.Fatalf("store calls = %d, want 3 (errors must not be cached)", store.calls)
	}
}
