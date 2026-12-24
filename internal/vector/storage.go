package vector

import "context"

type Storage interface {
	Upsert(ctx context.Context, points []Points) error
	Query(ctx context.Context, query Query) ([]QueryResult, error)
	Delete(ctx context.Context, ownerID, fileID int64) error
}

type Query struct {
	OwnerID   int64
	FileID    *int64
	FileIDs   []int64
	FileTypes []string
	Vector    []float32
	Limit     uint64
}

type QueryResult struct {
	FileID           int64
	OwnerID          int64
	VersionID        int64
	ChunkID          int64
	Ordinal          int
	TimestampSeconds *float64
	Score            float64
	Source           string
	Type             string
	S3Key            string
	Content          string
	Description      string
}

type Points struct {
	ID      string
	Vectors []float32
	Payload map[string]any
}
