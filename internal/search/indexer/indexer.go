package indexer

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/storage"
)

const (
	defaultPollInterval = 5 * time.Second
	defaultBatchSize    = 50
	defaultMaxAttempts  = 10
	maxContentBytes     = 1 << 20
	maxErrorLength      = 1000
)

var textExtensions = map[string]struct{}{
	"txt":  {},
	"md":   {},
	"csv":  {},
	"tsv":  {},
	"json": {},
	"log":  {},
	"xml":  {},
	"yaml": {},
	"yml":  {},
	"html": {},
	"htm":  {},
	"css":  {},
	"js":   {},
	"ts":   {},
	"tsx":  {},
	"jsx":  {},
	"go":   {},
	"rs":   {},
	"py":   {},
	"toml": {},
	"ini":  {},
}

type Indexer struct {
	files        *files.Queries
	storage      storage.Storage
	engine       search.Engine
	queue        queue.Queue
	pollInterval time.Duration
	batchSize    int
	maxAttempts  int
	cache        *cache.Cache
}

func New(pool *pgxpool.Pool, store storage.Storage, engine search.Engine, tasks queue.Queue) *Indexer {
	return &Indexer{
		files:        files.New(pool),
		storage:      store,
		engine:       engine,
		queue:        tasks,
		pollInterval: defaultPollInterval,
		batchSize:    defaultBatchSize,
		maxAttempts:  defaultMaxAttempts,
	}
}

func (i *Indexer) SetCache(c *cache.Cache) {
	if i != nil {
		i.cache = c
	}
}

func (i *Indexer) Run(ctx context.Context) {
	slog.Info("search indexer started")
	defer slog.Info("search indexer stopped")

	// Drain anything left unprocessed from before the process started.
	i.drainOutbox(ctx)

	ticker := time.NewTicker(i.pollInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}

		if i.queue != nil {
			eventID, err := i.queue.Dequeue(ctx, time.Second)
			if err == nil {
				i.processQueuedEvent(ctx, eventID)
			} else if ctx.Err() == nil && !errors.Is(err, queue.ErrEmpty) {
				slog.Warn("unable to read search index queue", slog.String("error", err.Error()))
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		} else {
			select {
			case <-ctx.Done():
				return
			case <-time.After(i.pollInterval):
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			i.drainOutbox(ctx)
		default:
		}
	}
}

func (i *Indexer) drainOutbox(ctx context.Context) {
	for {
		events, err := i.files.ListReadyOutboxEvents(ctx, files.ListReadyOutboxEventsParams{
			EventType:   search.EventFileIndex,
			MaxAttempts: int32(i.maxAttempts),
			BatchSize:   int32(i.batchSize),
		})
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("unable to list search outbox events", slog.String("error", err.Error()))
			}
			return
		}
		if len(events) == 0 {
			return
		}
		for _, event := range events {
			if ctx.Err() != nil {
				return
			}
			if err := i.processEvent(ctx, event); err != nil {
				slog.Warn(
					"search index event failed",
					slog.Int64("event_id", event.ID),
					slog.Int64("node_id", event.AggregateID),
					slog.String("error", err.Error()),
				)
			}
		}
	}
}

func (i *Indexer) processQueuedEvent(ctx context.Context, rawID string) {
	eventID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		slog.Warn("invalid search index queue message", slog.String("value", rawID))
		return
	}
	event, err := i.files.GetOutboxEvent(ctx, eventID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			slog.Warn("unable to load search outbox event", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
		return
	}
	if event.ProcessedAt.Valid || event.EventType != search.EventFileIndex || event.Attempts >= int32(i.maxAttempts) {
		return
	}
	if err := i.processEvent(ctx, event); err != nil {
		slog.Warn(
			"search index event failed",
			slog.Int64("event_id", event.ID),
			slog.Int64("node_id", event.AggregateID),
			slog.String("error", err.Error()),
		)
	}
}

func (i *Indexer) processEvent(ctx context.Context, event files.Outbox) error {
	if event.EventType != search.EventFileIndex {
		return nil
	}
	data, err := i.files.GetFileIndexData(ctx, event.AggregateID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if err := i.engine.Delete(ctx, event.AggregateID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			if i.cache != nil {
				i.cache.Bump(ctx, cache.SearchIndexVersionKey)
			}
			return i.completeEvent(ctx, event)
		}
		return i.failEvent(ctx, event, err)
	}

	size := int64(0)
	if data.SizeBytes != nil {
		size = *data.SizeBytes
	}
	mimeType := ""
	if data.MimeType != nil {
		mimeType = *data.MimeType
	}
	content := ""
	if data.IndexContentEnabled && isTextDocument(mimeType, data.Name) {
		raw, err := i.storage.Get(ctx, data.S3Key)
		if err != nil {
			return i.failEvent(ctx, event, err)
		}
		if len(raw) > maxContentBytes {
			raw = raw[:maxContentBytes]
		}
		content = strings.ToValidUTF8(string(raw), "")
		content = strings.ReplaceAll(content, "\x00", "")
	}

	uploadedAt := data.ModifiedAt.Time
	if !data.ModifiedAt.Valid {
		uploadedAt = time.Now()
	}
	descriptionParts := make([]string, 0, 2)
	if value := strings.TrimSpace(data.UserDescription); value != "" {
		descriptionParts = append(descriptionParts, value)
	}
	if data.DescriptionsEnabled {
		if value := strings.TrimSpace(data.AiDescription); value != "" {
			descriptionParts = append(descriptionParts, value)
		}
	}
	doc := search.Document{
		FileID:      data.ID,
		OwnerID:     data.OwnerID,
		Path:        data.Path,
		Name:        data.Name,
		FileType:    search.FileType(mimeType, data.Name),
		Extension:   search.Extension(data.Name),
		MimeType:    mimeType,
		SizeBytes:   size,
		UploadedAt:  uploadedAt,
		Description: strings.Join(descriptionParts, "\n\n"),
		Content:     content,
	}
	if err := i.engine.Index(ctx, doc); err != nil {
		return i.failEvent(ctx, event, err)
	}
	if i.cache != nil {
		i.cache.Bump(ctx, cache.SearchIndexVersionKey)
	}
	return i.completeEvent(ctx, event)
}

func (i *Indexer) completeEvent(ctx context.Context, event files.Outbox) error {
	if err := i.files.MarkOutboxProcessed(ctx, event.ID); err != nil {
		return err
	}
	return nil
}

func (i *Indexer) failEvent(ctx context.Context, event files.Outbox, cause error) error {
	message := cause.Error()
	if len(message) > maxErrorLength {
		message = message[:maxErrorLength]
	}
	if err := i.files.FailOutboxEvent(ctx, files.FailOutboxEventParams{ID: event.ID, LastError: message}); err != nil {
		return err
	}
	return cause
}

func isTextDocument(mimeType, name string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	if strings.HasPrefix(mimeType, "text/") ||
		mimeType == "application/json" ||
		mimeType == "application/xml" ||
		mimeType == "application/javascript" ||
		mimeType == "application/x-yaml" ||
		mimeType == "application/yaml" {
		return true
	}
	_, ok := textExtensions[search.Extension(name)]
	return ok
}
