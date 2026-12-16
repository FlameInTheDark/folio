package qdrant

import (
	"context"

	"github.com/FlameInTheDark/filo/internal/vector"
	"github.com/pkg/errors"
	"github.com/qdrant/go-client/qdrant"
)

type Storage struct {
	client      *qdrant.Client
	upsertBatch int
	searchTopK  uint64
	collection  string
}

type Config struct {
	Host                string
	Port                int
	APIKey              string
	UseTLS              bool
	Collection          string
	EmbeddingDimensions int
	UpsertBatch         int
	SearchTopK          uint64
}

func NewStorage(ctx context.Context, cfg Config) (*Storage, error) {
	client, err := qdrant.NewClient(&qdrant.Config{
		Host:   cfg.Host,
		Port:   cfg.Port,
		APIKey: cfg.APIKey,
		UseTLS: cfg.UseTLS,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to create qdrant client")
	}

	exist, err := client.CollectionExists(ctx, cfg.Collection)
	if err != nil {
		return nil, errors.Wrap(err, "unable to check qdrant collection")
	}
	if !exist {
		err := client.CreateCollection(
			ctx,
			&qdrant.CreateCollection{
				CollectionName: cfg.Collection,
				VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
					Size:     uint64(cfg.EmbeddingDimensions),
					Distance: qdrant.Distance_Cosine,
				}),
			},
		)
		if err != nil {
			return nil, errors.Wrap(err, "unable to create qdrant collection")
		}
	}

	return &Storage{
		client:      client,
		upsertBatch: cfg.UpsertBatch,
		searchTopK:  cfg.SearchTopK,
		collection:  cfg.Collection,
	}, nil
}

func (s *Storage) Upsert(ctx context.Context, points []vector.Points) error {
	for i := 0; i < len(points); i += s.upsertBatch {
		end := min(i+s.upsertBatch, len(points))
		batch := make([]*qdrant.PointStruct, 0, end-i)
		for _, p := range points[i:end] {
			batch = append(batch, &qdrant.PointStruct{
				Id:      qdrant.NewIDUUID(p.ID),
				Vectors: qdrant.NewVectors(p.Vectors...),
				Payload: qdrant.NewValueMap(p.Payload),
			})
		}
		if _, err := s.client.Upsert(ctx, &qdrant.UpsertPoints{
			CollectionName: s.collection,
			Wait:           qdrant.PtrOf(true),
			Points:         batch,
		}); err != nil {
			return errors.Wrap(err, "unable to upsert qdrant vector batch")
		}
	}
	return nil
}

func (s *Storage) Query(ctx context.Context, ownerId int64, s3Key string, fileType *string, vec []float32) ([]vector.QueryResult, error) {
	req := &qdrant.QueryPoints{
		CollectionName: s.collection,
		Query:          qdrant.NewQuery(vec...),
		Limit:          &s.searchTopK,
		WithPayload:    qdrant.NewWithPayload(true),
	}

	must := []*qdrant.Condition{
		qdrant.NewMatchInt("owner_id", ownerId),
		qdrant.NewMatchText("s3_key", s3Key),
	}
	if fileType != nil {
		must = append(must, qdrant.NewMatch("type", *fileType))
	}
	req.Filter = &qdrant.Filter{Must: must}

	pts, err := s.client.Query(ctx, req)
	if err != nil {
		return nil, errors.Wrap(err, "unable to query qdrant")
	}

	if len(pts) == 0 {
		return []vector.QueryResult{}, nil
	}

	results := make([]vector.QueryResult, len(pts))

	for _, p := range pts {
		pl := p.GetPayload()
		res := vector.QueryResult{}
		if id, ok := pl["file_id"]; ok {
			res.FileID = id.GetIntegerValue()
		}
		if oid, ok := pl["owner_id"]; ok {
			res.OwnerID = oid.GetIntegerValue()
		}
		if src, ok := pl["source"]; ok {
			res.Source = src.GetStringValue()
		}
		if s3, ok := pl["s3_key"]; ok {
			res.S3Key = s3.GetStringValue()
		}
		if c, ok := pl["content"]; ok {
			res.Content = c.GetStringValue()
		}
		if d, ok := pl["description"]; ok {
			res.Description = d.GetStringValue()
		}
		results = append(results, res)
	}

	return results, nil
}

func (s *Storage) Delete(ctx context.Context, ownerID, fileID int64) error {
	filter := &qdrant.Filter{Must: []*qdrant.Condition{
		qdrant.NewMatchInt("owner_id", ownerID),
		qdrant.NewMatchInt("file_id", fileID),
	}}
	n, err := s.client.Count(ctx, &qdrant.CountPoints{
		CollectionName: s.collection,
		Filter:         filter,
		Exact:          qdrant.PtrOf(true),
	})
	if err != nil {
		return errors.Wrap(err, "unable to find qdrant files to delete")
	}
	if n > 0 {
		_, err = s.client.Delete(ctx, &qdrant.DeletePoints{
			CollectionName: s.collection,
			Points:         qdrant.NewPointsSelectorFilter(filter),
			Wait:           qdrant.PtrOf(true),
		})
		if err != nil {
			return errors.Wrap(err, "unable to delete qdrant files")
		}
	}
	return nil
}
