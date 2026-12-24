package qdrant

import (
	"context"

	"github.com/FlameInTheDark/folio/internal/vector"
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

	upsertBatch := cfg.UpsertBatch
	if upsertBatch <= 0 {
		upsertBatch = 64
	}
	topK := cfg.SearchTopK
	if topK == 0 {
		topK = 5
	}

	return &Storage{
		client:      client,
		upsertBatch: upsertBatch,
		searchTopK:  topK,
		collection:  cfg.Collection,
	}, nil
}

func (s *Storage) Recreate(ctx context.Context, dimensions int) error {
	exist, err := s.client.CollectionExists(ctx, s.collection)
	if err != nil {
		return errors.Wrap(err, "unable to check qdrant collection")
	}
	if exist {
		if err := s.client.DeleteCollection(ctx, s.collection); err != nil {
			return errors.Wrap(err, "unable to delete qdrant collection")
		}
	}
	if err := s.client.CreateCollection(ctx, &qdrant.CreateCollection{
		CollectionName: s.collection,
		VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
			Size:     uint64(dimensions),
			Distance: qdrant.Distance_Cosine,
		}),
	}); err != nil {
		return errors.Wrap(err, "unable to recreate qdrant collection")
	}
	return nil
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

func (s *Storage) Query(ctx context.Context, query vector.Query) ([]vector.QueryResult, error) {
	limit := query.Limit
	if limit == 0 {
		limit = s.searchTopK
	}
	req := &qdrant.QueryPoints{
		CollectionName: s.collection,
		Query:          qdrant.NewQuery(query.Vector...),
		Limit:          &limit,
		WithPayload:    qdrant.NewWithPayload(true),
	}

	must := []*qdrant.Condition{
		qdrant.NewMatchInt("owner_id", query.OwnerID),
	}
	if query.FileID != nil {
		must = append(must, qdrant.NewMatchInt("file_id", *query.FileID))
	}
	if len(query.FileIDs) > 0 {
		must = append(must, qdrant.NewMatchInts("file_id", query.FileIDs...))
	}
	if len(query.FileTypes) > 0 {
		must = append(must, qdrant.NewMatchKeywords("type", query.FileTypes...))
	}
	req.Filter = &qdrant.Filter{Must: must}

	pts, err := s.client.Query(ctx, req)
	if err != nil {
		return nil, errors.Wrap(err, "unable to query qdrant")
	}
	if len(pts) == 0 {
		return []vector.QueryResult{}, nil
	}

	results := make([]vector.QueryResult, 0, len(pts))
	for _, p := range pts {
		pl := p.GetPayload()
		res := vector.QueryResult{}
		if id, ok := pl["file_id"]; ok {
			res.FileID = id.GetIntegerValue()
		}
		if oid, ok := pl["owner_id"]; ok {
			res.OwnerID = oid.GetIntegerValue()
		}
		if vid, ok := pl["version_id"]; ok {
			res.VersionID = vid.GetIntegerValue()
		}
		if cid, ok := pl["chunk_id"]; ok {
			res.ChunkID = cid.GetIntegerValue()
		}
		if ord, ok := pl["ordinal"]; ok {
			res.Ordinal = int(ord.GetIntegerValue())
		}
		if src, ok := pl["source"]; ok {
			res.Source = src.GetStringValue()
		}
		if typ, ok := pl["type"]; ok {
			res.Type = typ.GetStringValue()
		}
		if s3, ok := pl["s3_key"]; ok {
			res.S3Key = s3.GetStringValue()
		}
		if ts, ok := pl["timestamp_seconds"]; ok {
			value := ts.GetDoubleValue()
			res.TimestampSeconds = &value
		} else if res.Source == "video_frame" {
			// Older indexed video frames stored only the zero-based frame index as `page`.
			if page, ok := pl["page"]; ok {
				value := float64(page.GetIntegerValue())
				res.TimestampSeconds = &value
			}
		}
		if c, ok := pl["content"]; ok {
			res.Content = c.GetStringValue()
		}
		if d, ok := pl["description"]; ok {
			res.Description = d.GetStringValue()
		}
		if p.Score != 0 {
			res.Score = float64(p.Score)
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
	if _, err := s.client.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: s.collection,
		Points:         qdrant.NewPointsSelectorFilter(filter),
		Wait:           qdrant.PtrOf(true),
	}); err != nil {
		return errors.Wrap(err, "unable to delete qdrant files")
	}
	return nil
}
