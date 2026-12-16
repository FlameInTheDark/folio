package vector

import "context"

type Storage interface {
	Upsert(ctx context.Context, points []Points) error
	Query(ctx context.Context, ownerId int64, s3Key string, fileType *string, vec []float32) ([]QueryResult, error)
	Delete(ctx context.Context, ownerID, fileID int64) error
}

type QueryResult struct {
	FileID      int64
	OwnerID     int64
	Source      string
	Type        string
	S3Key       string
	Content     string
	Description string
}

type Points struct {
	ID      string
	Vectors []float32
	Payload map[string]any
}
