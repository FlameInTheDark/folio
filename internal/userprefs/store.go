package userprefs

import (
	"context"
	"fmt"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	dbsettings "github.com/FlameInTheDark/folio/internal/database/settings"
)

const cacheTTL = 5 * time.Minute

// Store wraps user_settings lookups with a best-effort cache. Callers that
// mutate user settings must call Invalidate.
type Store struct {
	q     *dbsettings.Queries
	cache *cache.Cache
}

func NewStore(q *dbsettings.Queries, c *cache.Cache) *Store {
	return &Store{q: q, cache: c}
}

func (s *Store) SetCache(c *cache.Cache) {
	if s != nil {
		s.cache = c
	}
}

func settingsCacheKey(userID int64) string {
	return fmt.Sprintf("userprefs:row:%d", userID)
}

func (s *Store) Row(ctx context.Context, userID int64) (dbsettings.UserSetting, error) {
	if s == nil || s.q == nil {
		return dbsettings.UserSetting{}, fmt.Errorf("user settings store is unavailable")
	}
	return cache.GetOrLoad(ctx, s.cache, settingsCacheKey(userID), cacheTTL, func(ctx context.Context) (dbsettings.UserSetting, error) {
		return s.q.GetUserSettings(ctx, userID)
	})
}

func (s *Store) Parsed(ctx context.Context, userID int64) Settings {
	if s == nil {
		return Defaults()
	}
	row, err := s.Row(ctx, userID)
	if err != nil {
		return Defaults()
	}
	return Parse(row.Settings)
}

func (s *Store) Invalidate(ctx context.Context, userID int64) {
	if s == nil || s.cache == nil {
		return
	}
	s.cache.Delete(ctx, settingsCacheKey(userID))
}
