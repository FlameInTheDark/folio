package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	prefix                = "folio:cache:"
	maxCachedValueBytes   = 4 << 20
	defaultOperationLimit = 2 * time.Second
)

// AuthGlobalVersionKey is bumped whenever cached authentication decisions must
// be invalidated for every user (for example after an admin disables a member
// or changes MFA/session policy).
const AuthGlobalVersionKey = "auth:global:version"

// WebDAVCredsVersionKey is bumped when WebDAV/CalDAV credentials or their
// owning users change so cached basic-auth principals are revalidated.
const WebDAVCredsVersionKey = "webdav:creds:version"

// SearchIndexVersionKey is bumped when files are added, removed or reindexed so
// cached search/retrieval results can be invalidated.
const SearchIndexVersionKey = "search:index:version"

// Client is the minimal Redis command surface used by Cache. *redis.Client is
// adapted automatically by New; tests can provide an in-memory implementation.
type Client interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, expiration time.Duration) error
	Del(ctx context.Context, keys ...string) error
	Incr(ctx context.Context, key string) (int64, error)
	Close() error
}

type redisClient struct {
	client *redis.Client
}

func (r redisClient) Get(ctx context.Context, key string) ([]byte, error) {
	return r.client.Get(ctx, key).Bytes()
}

func (r redisClient) Set(ctx context.Context, key string, value []byte, expiration time.Duration) error {
	return r.client.Set(ctx, key, value, expiration).Err()
}

func (r redisClient) Del(ctx context.Context, keys ...string) error {
	return r.client.Del(ctx, keys...).Err()
}

func (r redisClient) Incr(ctx context.Context, key string) (int64, error) {
	return r.client.Incr(ctx, key).Result()
}

func (r redisClient) Close() error {
	return r.client.Close()
}

// Cache is a small best-effort cache backed by KeyDB. A nil *Cache is valid and
// every operation becomes a no-op so callers can gracefully degrade when the
// cache is unavailable.
type Cache struct {
	client Client
	flight flightGroup
}

func New(ctx context.Context, addr, password string, db int) (*Cache, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return &Cache{client: redisClient{client: client}}, nil
}

// NewWithClient returns a Cache backed by a custom client. It is primarily
// useful for tests and embedded deployments; a nil client yields a nil cache.
func NewWithClient(client Client) *Cache {
	if client == nil {
		return nil
	}
	return &Cache{client: client}
}

func (c *Cache) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}

func (c *Cache) fullKey(key string) string {
	return prefix + key
}

func (c *Cache) operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, defaultOperationLimit)
}

func (c *Cache) Get(ctx context.Context, key string) ([]byte, bool) {
	if c == nil || c.client == nil {
		return nil, false
	}
	opCtx, cancel := c.operationContext(ctx)
	defer cancel()
	raw, err := c.client.Get(opCtx, c.fullKey(key))
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			slog.Debug("cache get failed", slog.String("key", key), slog.String("error", err.Error()))
		}
		return nil, false
	}
	return raw, true
}

func (c *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	if c == nil || c.client == nil || ttl <= 0 || len(value) > maxCachedValueBytes {
		return
	}
	opCtx, cancel := c.operationContext(ctx)
	defer cancel()
	if err := c.client.Set(opCtx, c.fullKey(key), value, jitter(ttl)); err != nil {
		slog.Debug("cache set failed", slog.String("key", key), slog.String("error", err.Error()))
	}
}

func (c *Cache) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) {
	if c == nil {
		return
	}
	raw, err := json.Marshal(value)
	if err != nil {
		slog.Debug("cache encode failed", slog.String("key", key), slog.String("error", err.Error()))
		return
	}
	c.Set(ctx, key, raw, ttl)
}

func (c *Cache) GetJSON(ctx context.Context, key string, dest any) bool {
	if c == nil {
		return false
	}
	raw, ok := c.Get(ctx, key)
	if !ok {
		return false
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		slog.Debug("cache decode failed", slog.String("key", key), slog.String("error", err.Error()))
		return false
	}
	return true
}

func (c *Cache) Delete(ctx context.Context, keys ...string) {
	if c == nil || c.client == nil || len(keys) == 0 {
		return
	}
	full := make([]string, 0, len(keys))
	for _, key := range keys {
		full = append(full, c.fullKey(key))
	}
	opCtx, cancel := c.operationContext(ctx)
	defer cancel()
	if err := c.client.Del(opCtx, full...); err != nil {
		slog.Debug("cache delete failed", slog.String("error", err.Error()))
	}
}

// Version returns the current generation for a key. Missing keys are version 0.
func (c *Cache) Version(ctx context.Context, key string) int64 {
	if c == nil || c.client == nil {
		return 0
	}
	opCtx, cancel := c.operationContext(ctx)
	defer cancel()
	raw, err := c.client.Get(opCtx, c.fullKey(key))
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			slog.Debug("cache version read failed", slog.String("key", key), slog.String("error", err.Error()))
		}
		return 0
	}
	value, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		slog.Debug("cache version parse failed", slog.String("key", key), slog.String("error", err.Error()))
		return 0
	}
	return value
}

// Bump increments a generation key without expiry.
func (c *Cache) Bump(ctx context.Context, key string) int64 {
	if c == nil || c.client == nil {
		return 0
	}
	opCtx, cancel := c.operationContext(ctx)
	defer cancel()
	value, err := c.client.Incr(opCtx, c.fullKey(key))
	if err != nil {
		slog.Debug("cache version bump failed", slog.String("key", key), slog.String("error", err.Error()))
		return 0
	}
	return value
}

// Load resolves a raw cache entry using single-flight protection on misses.
func (c *Cache) Load(ctx context.Context, key string, ttl time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error) {
	if c == nil {
		return load(ctx)
	}
	if raw, ok := c.Get(ctx, key); ok {
		return raw, nil
	}
	value, err := c.flight.Do(key, func() (any, error) {
		if raw, ok := c.Get(ctx, key); ok {
			return raw, nil
		}
		raw, err := load(ctx)
		if err != nil {
			return nil, err
		}
		c.Set(ctx, key, raw, ttl)
		return raw, nil
	})
	if err != nil {
		return nil, err
	}
	raw, _ := value.([]byte)
	return raw, nil
}

// GetOrLoad is the JSON-encoded equivalent of Load.
func GetOrLoad[T any](ctx context.Context, c *Cache, key string, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if c == nil {
		return load(ctx)
	}
	if raw, ok := c.Get(ctx, key); ok {
		var value T
		if json.Unmarshal(raw, &value) == nil {
			return value, nil
		}
	}
	value, err := c.flight.Do(key, func() (any, error) {
		if raw, ok := c.Get(ctx, key); ok {
			var value T
			if json.Unmarshal(raw, &value) == nil {
				return value, nil
			}
		}
		loaded, err := load(ctx)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(loaded)
		if err == nil {
			c.Set(ctx, key, raw, ttl)
		}
		return loaded, nil
	})
	if err != nil {
		return zero, err
	}
	typed, ok := value.(T)
	if !ok {
		return zero, errors.New("cache value type mismatch")
	}
	return typed, nil
}

func HashString(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func jitter(ttl time.Duration) time.Duration {
	if ttl < 2*time.Second {
		return ttl
	}
	// Spread expirations by at most ±10%.
	offset := (time.Now().UnixNano()%21 - 10) * int64(ttl) / 100
	return ttl + time.Duration(offset)
}

type flightCall struct {
	wg  sync.WaitGroup
	val any
	err error
}

type flightGroup struct {
	mu    sync.Mutex
	calls map[string]*flightCall
}

func (g *flightGroup) Do(key string, fn func() (any, error)) (any, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall)
	}
	if call, ok := g.calls[key]; ok {
		g.mu.Unlock()
		call.wg.Wait()
		return call.val, call.err
	}
	call := &flightCall{}
	call.wg.Add(1)
	g.calls[key] = call
	g.mu.Unlock()

	func() {
		defer func() {
			g.mu.Lock()
			delete(g.calls, key)
			g.mu.Unlock()
			call.wg.Done()
		}()
		call.val, call.err = fn()
	}()
	return call.val, call.err
}
