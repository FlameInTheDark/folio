package cache

import (
	"context"
	"testing"
	"time"
)

func TestNilCacheFallsBackToLoader(t *testing.T) {
	calls := 0
	value, err := GetOrLoad(context.Background(), nil, "test", time.Minute, func(context.Context) (string, error) {
		calls++
		return "loaded", nil
	})
	if err != nil || value != "loaded" || calls != 1 {
		t.Fatalf("GetOrLoad(nil) = %q, %v, calls %d", value, err, calls)
	}
	if raw, err := (*Cache)(nil).Load(context.Background(), "k", time.Minute, func(context.Context) ([]byte, error) {
		return []byte("raw"), nil
	}); err != nil || string(raw) != "raw" {
		t.Fatalf("Load(nil) = %q, %v", raw, err)
	}
}

func TestHashStringDistinguishesParts(t *testing.T) {
	if HashString("a", "bc") == HashString("ab", "c") {
		t.Fatal("hash should include part boundaries")
	}
	first := HashString("a", "b")
	if first != HashString("a", "b") {
		t.Fatal("hash should be deterministic")
	}
}

func TestJitterStaysNearTTL(t *testing.T) {
	ttl := 10 * time.Second
	got := jitter(ttl)
	if got < 9*time.Second || got > 11*time.Second {
		t.Fatalf("jitter(%v) = %v", ttl, got)
	}
	if jitter(500*time.Millisecond) != 500*time.Millisecond {
		t.Fatal("short TTL should not be jittered")
	}
}
