package cache_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
)

func newTestCache() *cache.Cache {
	return cache.NewWithClient(cachetest.NewMemory())
}

func TestNilCacheOperationsAreNoOps(t *testing.T) {
	var c *cache.Cache
	ctx := context.Background()
	if _, ok := c.Get(ctx, "k"); ok {
		t.Fatal("nil cache Get should miss")
	}
	c.Set(ctx, "k", []byte("v"), time.Minute)
	c.SetJSON(ctx, "k", map[string]string{"a": "b"}, time.Minute)
	var dest map[string]string
	if c.GetJSON(ctx, "k", &dest) {
		t.Fatal("nil cache GetJSON should miss")
	}
	c.Delete(ctx, "k")
	if got := c.Version(ctx, "version"); got != 0 {
		t.Fatalf("nil cache Version = %d, want 0", got)
	}
	if got := c.Bump(ctx, "version"); got != 0 {
		t.Fatalf("nil cache Bump = %d, want 0", got)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("nil cache Close = %v", err)
	}
	if cache.NewWithClient(nil) != nil {
		t.Fatal("NewWithClient(nil) should return nil")
	}
}

func TestCacheRawAndJSONOperations(t *testing.T) {
	c := newTestCache()
	defer func() { _ = c.Close() }()
	ctx := context.Background()

	if _, ok := c.Get(ctx, "missing"); ok {
		t.Fatal("missing key should not be found")
	}
	c.Set(ctx, "raw", []byte("value"), time.Minute)
	raw, ok := c.Get(ctx, "raw")
	if !ok || string(raw) != "value" {
		t.Fatalf("Get(raw) = %q, %v", raw, ok)
	}

	c.Set(ctx, "zero-ttl", []byte("value"), 0)
	if _, ok := c.Get(ctx, "zero-ttl"); ok {
		t.Fatal("zero TTL should not store a value")
	}
	c.Set(ctx, "too-large", make([]byte, 4<<20+1), time.Minute)
	if _, ok := c.Get(ctx, "too-large"); ok {
		t.Fatal("oversized value should not be stored")
	}

	type payload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	c.SetJSON(ctx, "json", payload{Name: "demo", Count: 3}, time.Minute)
	var decoded payload
	if !c.GetJSON(ctx, "json", &decoded) || decoded.Name != "demo" || decoded.Count != 3 {
		t.Fatalf("GetJSON = %+v", decoded)
	}
	var wrongType int
	if c.GetJSON(ctx, "json", &wrongType) {
		t.Fatal("GetJSON into incompatible type should fail")
	}

	c.Set(ctx, "corrupt", []byte("{"), time.Minute)
	if c.GetJSON(ctx, "corrupt", &decoded) {
		t.Fatal("corrupt JSON should not decode")
	}
	c.SetJSON(ctx, "unencodable", make(chan int), time.Minute)
	if _, ok := c.Get(ctx, "unencodable"); ok {
		t.Fatal("unencodable JSON should not be stored")
	}

	c.Delete(ctx, "raw", "json")
	if _, ok := c.Get(ctx, "raw"); ok {
		t.Fatal("Delete did not remove raw key")
	}
	if _, ok := c.Get(ctx, "json"); ok {
		t.Fatal("Delete did not remove JSON key")
	}
	c.Delete(ctx)
}

func TestCacheVersioning(t *testing.T) {
	c := newTestCache()
	ctx := context.Background()
	const versionKey = "test:version"

	if got := c.Version(ctx, versionKey); got != 0 {
		t.Fatalf("missing version = %d, want 0", got)
	}
	if got := c.Bump(ctx, versionKey); got != 1 {
		t.Fatalf("first Bump = %d, want 1", got)
	}
	if got := c.Bump(ctx, versionKey); got != 2 {
		t.Fatalf("second Bump = %d, want 2", got)
	}
	if got := c.Version(ctx, versionKey); got != 2 {
		t.Fatalf("Version = %d, want 2", got)
	}
	c.Set(ctx, versionKey, []byte("not-a-number"), time.Minute)
	if got := c.Version(ctx, versionKey); got != 0 {
		t.Fatalf("invalid version = %d, want 0", got)
	}
}

func TestCacheLoadAndGetOrLoad(t *testing.T) {
	c := newTestCache()
	ctx := context.Background()

	rawCalls := 0
	for range 2 {
		raw, err := c.Load(ctx, "raw-load", time.Minute, func(context.Context) ([]byte, error) {
			rawCalls++
			return []byte("payload"), nil
		})
		if err != nil || string(raw) != "payload" {
			t.Fatalf("Load = %q, %v", raw, err)
		}
	}
	if rawCalls != 1 {
		t.Fatalf("Load loader calls = %d, want 1", rawCalls)
	}

	type result struct {
		Value string `json:"value"`
	}
	jsonCalls := 0
	for range 2 {
		got, err := cache.GetOrLoad(ctx, c, "json-load", time.Minute, func(context.Context) (result, error) {
			jsonCalls++
			return result{Value: "ok"}, nil
		})
		if err != nil || got.Value != "ok" {
			t.Fatalf("GetOrLoad = %+v, %v", got, err)
		}
	}
	if jsonCalls != 1 {
		t.Fatalf("GetOrLoad loader calls = %d, want 1", jsonCalls)
	}

	// Corrupt cache entries are ignored and replaced by a fresh load.
	c.Set(ctx, "corrupt-load", []byte("{"), time.Minute)
	got, err := cache.GetOrLoad(ctx, c, "corrupt-load", time.Minute, func(context.Context) (result, error) {
		return result{Value: "fresh"}, nil
	})
	if err != nil || got.Value != "fresh" {
		t.Fatalf("GetOrLoad(corrupt) = %+v, %v", got, err)
	}

	loadErr := errors.New("load failed")
	if _, err := cache.GetOrLoad(ctx, c, "error-load", time.Minute, func(context.Context) (result, error) {
		return result{}, loadErr
	}); !errors.Is(err, loadErr) {
		t.Fatalf("GetOrLoad error = %v, want %v", err, loadErr)
	}
	if _, ok := c.Get(ctx, "error-load"); ok {
		t.Fatal("failed load should not be cached")
	}
}

func TestCacheSingleflightCoalescesConcurrentLoads(t *testing.T) {
	c := newTestCache()
	type result struct {
		Value int `json:"value"`
	}
	var calls atomic.Int32
	start := make(chan struct{})
	const workers = 16
	var wg sync.WaitGroup
	results := make([]result, workers)
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errs[index] = cache.GetOrLoad(context.Background(), c, "shared", time.Minute, func(context.Context) (result, error) {
				calls.Add(1)
				time.Sleep(20 * time.Millisecond)
				return result{Value: 42}, nil
			})
		}(i)
	}
	close(start)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent loader calls = %d, want 1", calls.Load())
	}
	for i := range workers {
		if errs[i] != nil || results[i].Value != 42 {
			t.Fatalf("worker %d result = %+v, err = %v", i, results[i], errs[i])
		}
	}
}

type failingClient struct{}

func (failingClient) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("get failed")
}
func (failingClient) Set(context.Context, string, []byte, time.Duration) error {
	return errors.New("set failed")
}
func (failingClient) Del(context.Context, ...string) error {
	return errors.New("del failed")
}
func (failingClient) Incr(context.Context, string) (int64, error) {
	return 0, errors.New("incr failed")
}
func (failingClient) Close() error { return nil }

func TestCacheDegradesWhenBackendFails(t *testing.T) {
	c := cache.NewWithClient(failingClient{})
	ctx := context.Background()
	if _, ok := c.Get(ctx, "k"); ok {
		t.Fatal("failed Get should miss")
	}
	c.Set(ctx, "k", []byte("v"), time.Minute)
	c.SetJSON(ctx, "k", map[string]string{"a": "b"}, time.Minute)
	var dest map[string]string
	if c.GetJSON(ctx, "k", &dest) {
		t.Fatal("failed GetJSON should miss")
	}
	c.Delete(ctx, "k")
	if got := c.Version(ctx, "v"); got != 0 {
		t.Fatalf("failed Version = %d, want 0", got)
	}
	if got := c.Bump(ctx, "v"); got != 0 {
		t.Fatalf("failed Bump = %d, want 0", got)
	}
	raw, err := c.Load(ctx, "k", time.Minute, func(context.Context) ([]byte, error) {
		return []byte("loaded"), nil
	})
	if err != nil || !bytes.Equal(raw, []byte("loaded")) {
		t.Fatalf("Load with failing cache = %q, %v", raw, err)
	}
	value, err := cache.GetOrLoad(ctx, c, "k", time.Minute, func(context.Context) (string, error) {
		return "loaded", nil
	})
	if err != nil || value != "loaded" {
		t.Fatalf("GetOrLoad with failing cache = %q, %v", value, err)
	}
}
