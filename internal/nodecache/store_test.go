package nodecache

import (
	"context"
	"testing"
)

func TestStoreUnavailableGuards(t *testing.T) {
	ctx := context.Background()
	stores := []*Store{nil, New(nil, nil)}
	for i, store := range stores {
		if _, err := store.GetNode(ctx, 1); err == nil {
			t.Errorf("store %d GetNode() = nil error, want unavailable", i)
		}
		if _, err := store.GetRoot(ctx, 1); err == nil {
			t.Errorf("store %d GetRoot() = nil error, want unavailable", i)
		}
		if _, err := store.CanRead(ctx, 1, 2); err == nil {
			t.Errorf("store %d CanRead() = nil error, want unavailable", i)
		}
		if _, err := store.CanWrite(ctx, 1, 2); err == nil {
			t.Errorf("store %d CanWrite() = nil error, want unavailable", i)
		}
		if _, err := store.Ancestors(ctx, 1); err == nil {
			t.Errorf("store %d Ancestors() = nil error, want unavailable", i)
		}
		if _, err := store.FindShareRoot(ctx, 1, 2); err == nil {
			t.Errorf("store %d FindShareRoot() = nil error, want unavailable", i)
		}
	}
}
