package keydb

import (
	"context"
	"time"

	"github.com/pkg/errors"
	"github.com/redis/go-redis/v9"

	"github.com/FlameInTheDark/folio/internal/queue"
)

type Config struct {
	Address  string
	Password string
	DB       int
	Key      string
}

type Queue struct {
	client *redis.Client
	key    string
}

func New(ctx context.Context, cfg Config) (*Queue, error) {
	key := cfg.Key
	if key == "" {
		key = "folio:search:index"
	}
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Address,
		Password: cfg.Password,
		DB:       cfg.DB,
	})

	deadline := time.Now().Add(30 * time.Second)
	var lastErr error
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := client.Ping(pingCtx).Err()
		cancel()
		if err == nil {
			break
		}
		lastErr = err
		if ctx.Err() != nil {
			_ = client.Close()
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			_ = client.Close()
			return nil, errors.Wrap(lastErr, "unable to connect to keydb")
		}
		select {
		case <-ctx.Done():
			_ = client.Close()
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	return &Queue{client: client, key: key}, nil
}

func (q *Queue) Enqueue(ctx context.Context, value string) error {
	if err := q.client.LPush(ctx, q.key, value).Err(); err != nil {
		return errors.Wrap(err, "unable to enqueue task")
	}
	return nil
}

func (q *Queue) Dequeue(ctx context.Context, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = time.Second
	}
	result, err := q.client.BRPop(ctx, timeout, q.key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", queue.ErrEmpty
		}
		return "", err
	}
	if len(result) < 2 {
		return "", queue.ErrEmpty
	}
	return result[1], nil
}

func (q *Queue) Close() error {
	return q.client.Close()
}
