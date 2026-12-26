// Package cachetest provides an in-memory cache.Client implementation for tests.
package cachetest

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/redis/go-redis/v9"
)

type entry struct {
	value     []byte
	expiresAt time.Time
}

// Memory is a concurrency-safe in-memory implementation of cache.Client.
type Memory struct {
	mu   sync.Mutex
	data map[string]entry
}

var _ cache.Client = (*Memory)(nil)

func NewMemory() *Memory {
	return &Memory{data: make(map[string]entry)}
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.data[key]
	if !ok {
		return nil, redis.Nil
	}
	if !item.expiresAt.IsZero() && time.Now().After(item.expiresAt) {
		delete(m.data, key)
		return nil, redis.Nil
	}
	return append([]byte(nil), item.value...), nil
}

func (m *Memory) Set(_ context.Context, key string, value []byte, expiration time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	item := entry{value: append([]byte(nil), value...)}
	if expiration > 0 {
		item.expiresAt = time.Now().Add(expiration)
	}
	m.data[key] = item
	return nil
}

func (m *Memory) Del(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range keys {
		delete(m.data, key)
	}
	return nil
}

func (m *Memory) Incr(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.data[key]
	var value int64
	if ok {
		parsed, err := strconv.ParseInt(string(item.value), 10, 64)
		if err != nil {
			return 0, err
		}
		value = parsed
	}
	value++
	item.value = []byte(strconv.FormatInt(value, 10))
	m.data[key] = item
	return value, nil
}

func (m *Memory) Close() error {
	return nil
}
