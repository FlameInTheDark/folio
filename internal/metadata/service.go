package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/storage"
)

var ErrNotFound = errors.New("file not found")

type Config struct {
	MaxFileBytes     int64
	ExifToolTimeout  time.Duration
	FFprobeTimeout   time.Duration
	PDFTimeout       time.Duration
	OverallTimeout   time.Duration
	ToolOutputBytes  int64
	MaxTags          int
	MaxTagValueChars int
	MaxJSONBytes     int
	Concurrency      int
	PollInterval     time.Duration
	BatchSize        int
	MaxAttempts      int
	TempDir          string
	ExifToolPath     string
	FFprobePath      string
	PDFInfoPath      string
	PDFFontsPath     string
	PDFImagesPath    string
}

func DefaultConfig() Config {
	return Config{
		MaxFileBytes:     500 << 20,
		ExifToolTimeout:  20 * time.Second,
		FFprobeTimeout:   30 * time.Second,
		PDFTimeout:       15 * time.Second,
		OverallTimeout:   2 * time.Minute,
		ToolOutputBytes:  1 << 20,
		MaxTags:          1000,
		MaxTagValueChars: 4096,
		MaxJSONBytes:     256 << 10,
		Concurrency:      2,
		PollInterval:     5 * time.Second,
		BatchSize:        25,
		MaxAttempts:      5,
		ExifToolPath:     "exiftool",
		FFprobePath:      "ffprobe",
		PDFInfoPath:      "pdfinfo",
		PDFFontsPath:     "pdffonts",
		PDFImagesPath:    "pdfimages",
	}
}

func (c Config) Normalized() Config {
	d := DefaultConfig()
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = d.MaxFileBytes
	}
	if c.ExifToolTimeout <= 0 {
		c.ExifToolTimeout = d.ExifToolTimeout
	}
	if c.FFprobeTimeout <= 0 {
		c.FFprobeTimeout = d.FFprobeTimeout
	}
	if c.PDFTimeout <= 0 {
		c.PDFTimeout = d.PDFTimeout
	}
	if c.OverallTimeout <= 0 {
		c.OverallTimeout = d.OverallTimeout
	}
	if c.ToolOutputBytes <= 0 {
		c.ToolOutputBytes = d.ToolOutputBytes
	}
	if c.MaxTags <= 0 {
		c.MaxTags = d.MaxTags
	}
	if c.MaxTagValueChars <= 0 {
		c.MaxTagValueChars = d.MaxTagValueChars
	}
	if c.MaxJSONBytes <= 0 {
		c.MaxJSONBytes = d.MaxJSONBytes
	}
	if c.Concurrency <= 0 {
		c.Concurrency = d.Concurrency
	}
	if c.PollInterval <= 0 {
		c.PollInterval = d.PollInterval
	}
	if c.BatchSize <= 0 {
		c.BatchSize = d.BatchSize
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = d.MaxAttempts
	}
	if c.ExifToolPath == "" {
		c.ExifToolPath = d.ExifToolPath
	}
	if c.FFprobePath == "" {
		c.FFprobePath = d.FFprobePath
	}
	if c.PDFInfoPath == "" {
		c.PDFInfoPath = d.PDFInfoPath
	}
	if c.PDFFontsPath == "" {
		c.PDFFontsPath = d.PDFFontsPath
	}
	if c.PDFImagesPath == "" {
		c.PDFImagesPath = d.PDFImagesPath
	}
	return c
}

type Service struct {
	pool      *pgxpool.Pool
	files     *files.Queries
	storage   storage.Storage
	queue     queue.Queue
	id        *snowflake.Node
	archives  *archivepkg.Service
	extractor *Extractor
	cfg       Config
}

func NewService(pool *pgxpool.Pool, store storage.Storage, tasks queue.Queue, id *snowflake.Node, cfg Config) *Service {
	cfg = cfg.Normalized()
	archives := archivepkg.NewService(store)
	return &Service{
		pool:      pool,
		files:     files.New(pool),
		storage:   store,
		queue:     tasks,
		id:        id,
		archives:  archives,
		extractor: NewExtractor(cfg, archives),
		cfg:       cfg,
	}
}

func (s *Service) SetCache(c *cache.Cache) {
	if s != nil && s.archives != nil {
		s.archives.SetCache(c)
	}
}

func (s *Service) Config() Config {
	if s == nil {
		return DefaultConfig()
	}
	return s.cfg
}

type eventPayload struct {
	NodeID    int64  `json:"node_id"`
	VersionID int64  `json:"version_id"`
	OwnerID   int64  `json:"owner_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func insertEvent(ctx context.Context, q *files.Queries, idGen *snowflake.Node, nodeID, versionID, ownerID int64, reason string) (int64, error) {
	if idGen == nil {
		return 0, errors.New("metadata event id generator is nil")
	}
	if err := q.UpsertFileMetadataPending(ctx, files.UpsertFileMetadataPendingParams{
		NodeID:    nodeID,
		VersionID: versionID,
	}); err != nil {
		return 0, err
	}
	payload, err := json.Marshal(eventPayload{
		NodeID:    nodeID,
		VersionID: versionID,
		OwnerID:   ownerID,
		Reason:    reason,
	})
	if err != nil {
		return 0, err
	}
	eventID := idGen.Generate().Int64()
	if err := q.InsertOutbox(ctx, files.InsertOutboxParams{
		ID:          eventID,
		EventType:   EventFileMetadata,
		AggregateID: nodeID,
		Payload:     payload,
	}); err != nil {
		return 0, err
	}
	return eventID, nil
}

// QueueVersion marks a file version as pending metadata extraction and writes
// an outbox event using the provided transaction-bound queries. Callers enqueue
// the returned event ID after the transaction commits.
func QueueVersion(ctx context.Context, q *files.Queries, idGen *snowflake.Node, nodeID, versionID, ownerID int64, reason string) (int64, error) {
	return insertEvent(ctx, q, idGen, nodeID, versionID, ownerID, reason)
}

// QueueVersionTx is the pgx.Tx convenience wrapper around QueueVersion.
func QueueVersionTx(ctx context.Context, tx pgx.Tx, idGen *snowflake.Node, nodeID, versionID, ownerID int64, reason string) (int64, error) {
	return QueueVersion(ctx, files.New(tx), idGen, nodeID, versionID, ownerID, reason)
}

func (s *Service) Get(ctx context.Context, nodeID int64) (*Response, error) {
	row, err := s.files.GetNodeFileMetadata(ctx, nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	status := row.MetadataStatus
	if status == "" {
		status = StatusNone
	}
	metadata := row.Metadata
	if len(metadata) == 0 || string(metadata) == "null" {
		metadata = []byte("{}")
	}
	stale := row.MetadataVersionID != 0 && row.MetadataVersionID != row.CurrentVersionID
	resp := &Response{
		NodeID:    row.NodeID,
		VersionID: row.CurrentVersionID,
		Status:    status,
		Stale:     stale,
		Basic: BasicInfo{
			Name:             row.Name,
			Kind:             KindFor(row.Name, row.MimeType),
			Extension:        extensionOf(row.Name),
			SizeBytes:        row.SizeBytes,
			MimeType:         row.MimeType,
			SHA256:           row.Sha256,
			VersionID:        row.CurrentVersionID,
			VersionNumber:    row.VersionNo,
			IndexStatus:      row.IndexStatus,
			ModifiedAt:       timePtr(row.ModifiedAt),
			VersionCreatedAt: timePtr(row.VersionCreatedAt),
		},
		Metadata:         metadata,
		Error:            row.MetadataError,
		ExtractedAt:      timePtr(row.ExtractedAt),
		UpdatedAt:        timePtr(row.MetadataUpdatedAt),
		ExtractorVersion: int(row.ExtractorVersion),
	}
	return resp, nil
}

// Refresh marks the current version for re-extraction, retaining existing
// metadata while the refresh is pending. It is idempotent while a refresh for
// the same version is already pending or processing.
func (s *Service) Refresh(ctx context.Context, nodeID int64) (bool, error) {
	var eventID int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := nodes.New(tx)
		n, err := nq.GetNodeForUpdate(ctx, nodeID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if n.DeletedAt.Valid || n.Kind != nodes.NodeKindFile || n.CurrentVersionID == nil {
			return ErrNotFound
		}
		fq := s.files.WithTx(tx)
		existing, rowErr := fq.GetFileMetadataRowForUpdate(ctx, nodeID)
		if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
			return rowErr
		}
		if rowErr == nil && existing.VersionID == *n.CurrentVersionID &&
			(existing.Status == StatusPending || existing.Status == StatusProcessing) {
			return nil
		}
		if err := fq.UpsertFileMetadataRefreshPending(ctx, files.UpsertFileMetadataRefreshPendingParams{
			NodeID:    nodeID,
			VersionID: *n.CurrentVersionID,
		}); err != nil {
			return err
		}
		ev, err := insertEvent(ctx, fq, s.id, nodeID, *n.CurrentVersionID, n.OwnerID, "refresh")
		if err != nil {
			return err
		}
		eventID = ev
		return nil
	})
	if err != nil {
		return false, err
	}
	if eventID == 0 {
		return false, nil
	}
	if s.queue != nil {
		if err := s.queue.Enqueue(ctx, strconv.FormatInt(eventID, 10)); err != nil {
			slog.Warn("unable to enqueue metadata refresh event", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
	}
	return true, nil
}

func timePtr(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
