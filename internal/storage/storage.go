package storage

import (
	"context"
	"io"
)

type Storage interface {
	Put(ctx context.Context, object string, reader io.Reader) error
	Get(ctx context.Context, object string) ([]byte, error)
	ListObjects(ctx context.Context, prefix string) ([]ObjectMeta, error)
}
