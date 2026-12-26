package storage

import (
	"context"
	"strconv"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
)

const (
	presignCacheTTL     = 25 * time.Minute
	presignMinRemaining = 2 * time.Minute
)

type cachedPresign struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PresignGetCached returns a cached presigned GET URL when it still has enough
// validity left. Callers must perform authorization checks before calling.
func PresignGetCached(ctx context.Context, cacheStore *cache.Cache, store Storage, key, mimeType string, inline bool) (string, time.Time, error) {
	if cacheStore != nil {
		cacheKey := "presign:get:" + cache.HashString(key, mimeType, strconv.FormatBool(inline))
		var cached cachedPresign
		if cacheStore.GetJSON(ctx, cacheKey, &cached) && time.Until(cached.ExpiresAt) > presignMinRemaining {
			return cached.URL, cached.ExpiresAt, nil
		}
		url, err := store.PresignGet(ctx, key, mimeType, inline)
		if err != nil {
			return "", time.Time{}, err
		}
		expiresAt := time.Now().Add(30 * time.Minute)
		cacheStore.SetJSON(ctx, cacheKey, cachedPresign{URL: url, ExpiresAt: expiresAt}, presignCacheTTL)
		return url, expiresAt, nil
	}
	url, err := store.PresignGet(ctx, key, mimeType, inline)
	if err != nil {
		return "", time.Time{}, err
	}
	return url, time.Now().Add(30 * time.Minute), nil
}
