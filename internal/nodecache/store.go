package nodecache

import (
	"context"
	"fmt"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

const (
	nodeTTL      = 20 * time.Second
	rootTTL      = 10 * time.Minute
	aclTTL       = 20 * time.Second
	ancestorsTTL = time.Minute
	shareRootTTL = 30 * time.Second
)

// Store provides short-lived cached access to hot node metadata and ACL checks.
type Store struct {
	q     *nodes.Queries
	cache *cache.Cache
}

func New(q *nodes.Queries, c *cache.Cache) *Store {
	return &Store{q: q, cache: c}
}

func (s *Store) GetNode(ctx context.Context, id int64) (nodes.Node, error) {
	if s == nil || s.q == nil {
		return nodes.Node{}, fmt.Errorf("node cache is unavailable")
	}
	if s.cache == nil {
		return s.q.GetNode(ctx, id)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:item:%d", id), nodeTTL, func(ctx context.Context) (nodes.Node, error) {
		return s.q.GetNode(ctx, id)
	})
}

func (s *Store) GetRoot(ctx context.Context, ownerID int64) (nodes.Node, error) {
	if s == nil || s.q == nil {
		return nodes.Node{}, fmt.Errorf("node cache is unavailable")
	}
	if s.cache == nil {
		return s.q.GetRootNode(ctx, ownerID)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:root:%d", ownerID), rootTTL, func(ctx context.Context) (nodes.Node, error) {
		return s.q.GetRootNode(ctx, ownerID)
	})
}

func (s *Store) CanRead(ctx context.Context, nodeID, userID int64) (bool, error) {
	if s == nil || s.q == nil {
		return false, fmt.Errorf("node cache is unavailable")
	}
	load := func(ctx context.Context) (bool, error) {
		return s.q.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: nodeID, UserID: userID})
	}
	if s.cache == nil {
		return load(ctx)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:read:%d:%d", nodeID, userID), aclTTL, load)
}

func (s *Store) CanWrite(ctx context.Context, nodeID, userID int64) (bool, error) {
	if s == nil || s.q == nil {
		return false, fmt.Errorf("node cache is unavailable")
	}
	load := func(ctx context.Context) (bool, error) {
		return s.q.CanWriteNode(ctx, nodes.CanWriteNodeParams{NodeID: nodeID, UserID: userID})
	}
	if s.cache == nil {
		return load(ctx)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:write:%d:%d", nodeID, userID), aclTTL, load)
}

func (s *Store) Ancestors(ctx context.Context, id int64) ([]nodes.ListAncestorsRow, error) {
	if s == nil || s.q == nil {
		return nil, fmt.Errorf("node cache is unavailable")
	}
	load := func(ctx context.Context) ([]nodes.ListAncestorsRow, error) {
		return s.q.ListAncestors(ctx, id)
	}
	if s.cache == nil {
		return load(ctx)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:ancestors:%d", id), ancestorsTTL, load)
}

func (s *Store) FindShareRoot(ctx context.Context, nodeID, userID int64) (int64, error) {
	if s == nil || s.q == nil {
		return 0, fmt.Errorf("node cache is unavailable")
	}
	load := func(ctx context.Context) (int64, error) {
		row, err := s.q.FindShareRoot(ctx, nodes.FindShareRootParams{NodeID: nodeID, UserID: userID})
		if err != nil {
			return 0, err
		}
		return row, nil
	}
	if s.cache == nil {
		return load(ctx)
	}
	return cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("node:shareroot:%d:%d", nodeID, userID), shareRootTTL, load)
}
