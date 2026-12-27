package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/FlameInTheDark/folio/internal/vector"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
)

func New(
	pool *pgxpool.Pool,
	store storage.Storage,
	embedder llm.Embedding,
	vectors vector.Storage,
	tasks queue.Queue,
	id *snowflake.Node,
	model string,
) *Ingester {
	return &Ingester{
		pool:         pool,
		files:        dbfiles.New(pool),
		storage:      store,
		embedder:     embedder,
		vectors:      vectors,
		queue:        tasks,
		id:           id,
		model:        model,
		enabled:      true,
		processMedia: true,
		pollInterval: defaultPollInterval,
		batchSize:    defaultBatchSize,
		maxAttempts:  defaultMaxAttempts,
		archives:     archivepkg.NewService(store),
	}
}

func (i *Ingester) SetNotifier(service *notifications.Service) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.notifier = service
}

func (i *Ingester) SetCache(c *cache.Cache) {
	if i == nil {
		return
	}
	i.mu.Lock()
	i.cache = c
	i.mu.Unlock()
	if i.archives != nil {
		i.archives.SetCache(c)
	}
}

func (i *Ingester) notifyIndexResult(ctx context.Context, data dbfiles.GetFileIngestDataRow, status string) {
	i.mu.RLock()
	notifier := i.notifier
	i.mu.RUnlock()
	if notifier == nil {
		return
	}
	title := data.Name + " is ready for AI Search"
	typ := "file_indexed"
	switch status {
	case "failed":
		title = data.Name + " failed AI indexing"
		typ = "file_index_failed"
	case "skipped":
		title = data.Name + " was skipped for AI Search"
		typ = "file_index_skipped"
	}
	dedupe := fmt.Sprintf("file_index:%d:%d:%s", data.ID, data.VersionID, status)
	_, _, err := notifier.Create(ctx, notifications.Input{
		UserID:   data.OwnerID,
		Type:     typ,
		Category: "ai_indexing",
		Title:    title,
		Body:     "AI Search",
		Dedupe:   dedupe,
		Data:     notifications.TargetData("file", data.ID, nil),
	})
	if err != nil {
		slog.Warn("unable to create index notification", slog.Int64("file_id", data.ID), slog.String("error", err.Error()))
	}
}

func (i *Ingester) UpdateRuntime(embedder llm.Embedding, model string, embeddingDims int, enabled, processMedia bool, describer llm.Describer, describerModel string, vision, audio bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.embedder = embedder
	if strings.TrimSpace(model) != "" {
		i.model = model
	}
	if embeddingDims > 0 {
		i.embeddingDims = embeddingDims
	}
	i.describer = describer
	i.describerModel = describerModel
	i.vision = vision
	i.audio = audio
	i.enabled = enabled
	i.processMedia = processMedia
}

func (i *Ingester) runtimeConfig() (llm.Embedding, string, bool, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.embedder, i.model, i.enabled, i.processMedia
}

func (i *Ingester) embeddingCacheIdentity() (string, int, *cache.Cache) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.model, i.embeddingDims, i.cache
}

func (i *Ingester) descriptionConfig() (llm.Describer, string, bool, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.describer, i.describerModel, i.vision, i.audio
}

func (i *Ingester) available() bool {
	embedder, _, enabled, _ := i.runtimeConfig()
	return enabled && embedder != nil && i.vectors != nil
}

func (i *Ingester) Run(ctx context.Context) {
	slog.Info("ingestion worker started")
	defer slog.Info("ingestion worker stopped")

	ticker := time.NewTicker(i.pollInterval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}
		if !i.available() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}

		if i.queue != nil {
			eventID, err := i.queue.Dequeue(ctx, time.Second)
			if err == nil {
				i.processQueuedEvent(ctx, eventID)
			} else if ctx.Err() == nil && !errors.Is(err, queue.ErrEmpty) {
				slog.Warn("unable to read ingestion queue", slog.String("error", err.Error()))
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

func (i *Ingester) drainOutbox(ctx context.Context) {
	for {
		events, err := i.files.ListReadyOutboxEvents(ctx, dbfiles.ListReadyOutboxEventsParams{
			EventType:   EventFileIngest,
			MaxAttempts: int32(i.maxAttempts),
			BatchSize:   int32(i.batchSize),
		})
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("unable to list ingestion outbox events", slog.String("error", err.Error()))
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
					"ingestion event failed",
					slog.Int64("event_id", event.ID),
					slog.Int64("node_id", event.AggregateID),
					slog.String("error", err.Error()),
				)
			}
		}
	}
}

func (i *Ingester) processQueuedEvent(ctx context.Context, rawID string) {
	eventID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		slog.Warn("invalid ingestion queue message", slog.String("value", rawID))
		return
	}
	event, err := i.files.GetOutboxEvent(ctx, eventID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			slog.Warn("unable to load ingestion outbox event", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
		return
	}
	if event.ProcessedAt.Valid || event.EventType != EventFileIngest || event.Attempts >= int32(i.maxAttempts) {
		return
	}
	if err := i.processEvent(ctx, event); err != nil {
		slog.Warn(
			"ingestion event failed",
			slog.Int64("event_id", event.ID),
			slog.Int64("node_id", event.AggregateID),
			slog.String("error", err.Error()),
		)
	}
}

func (i *Ingester) processEvent(ctx context.Context, event dbfiles.Outbox) error {
	if event.EventType != EventFileIngest {
		return nil
	}
	embedder, model, enabled, processMedia := i.runtimeConfig()
	if !enabled || embedder == nil || i.vectors == nil {
		return nil
	}

	var payload fileIngestPayload
	_ = json.Unmarshal(event.Payload, &payload)

	data, err := i.files.GetFileIngestData(ctx, event.AggregateID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if payload.OwnerID != 0 {
				if err := i.vectors.Delete(ctx, payload.OwnerID, event.AggregateID); err != nil {
					return i.failEvent(ctx, event, err)
				}
			}
			if err := i.files.DeleteChunksForFile(ctx, event.AggregateID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			i.bumpSearchIndex(ctx)
			return i.completeEvent(ctx, event)
		}
		return i.failEvent(ctx, event, err)
	}

	_ = i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
		ID:     data.VersionID,
		Status: dbfiles.IndexStatusProcessing,
	})

	count, err := i.ingestFile(ctx, data, payload.ProfileID, embedder, model, processMedia)
	if err != nil {
		switch {
		case errors.Is(err, errUnsupported), errors.Is(err, errEmpty), errors.Is(err, errPolicyOff):
			if err := i.vectors.Delete(ctx, data.OwnerID, data.ID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			if err := i.files.DeleteChunksForFile(ctx, data.ID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			_ = i.files.MarkFileVersionSkipped(ctx, data.VersionID)
			i.notifyIndexResult(ctx, data, "skipped")
			i.bumpSearchIndex(ctx)
			return i.completeEvent(ctx, event)
		default:
			_ = i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
				ID:     data.VersionID,
				Status: dbfiles.IndexStatusFailed,
			})
			i.bumpSearchIndex(ctx)
			i.notifyIndexResult(ctx, data, "failed")
			return i.failEvent(ctx, event, err)
		}
	}
	if count == 0 {
		_ = i.files.MarkFileVersionSkipped(ctx, data.VersionID)
		i.notifyIndexResult(ctx, data, "skipped")
		i.bumpSearchIndex(ctx)
		return i.completeEvent(ctx, event)
	}
	if err := i.files.MarkFileVersionIndexed(ctx, data.VersionID); err != nil {
		return i.failEvent(ctx, event, err)
	}
	i.bumpSearchIndex(ctx)
	i.notifyIndexResult(ctx, data, "indexed")
	return i.completeEvent(ctx, event)
}

func (i *Ingester) bumpSearchIndex(ctx context.Context) {
	if i != nil && i.cache != nil {
		i.cache.Bump(ctx, cache.SearchIndexVersionKey)
	}
}

func (i *Ingester) folderPolicy(ctx context.Context, nodeID int64) (ingestFolderPolicy, error) {
	rows, err := i.files.ListPolicyChain(ctx, nodeID)
	if err != nil {
		return ingestFolderPolicy{}, err
	}
	// ListPolicyChain returns deepest ancestors first, so the first defined value wins.
	policy := ingestFolderPolicy{Mode: dbfiles.IngestModeOff, GenerateDescriptions: nil}
	modeSet := false
	for _, row := range rows {
		if !modeSet && row.Mode != dbfiles.IngestModeInherit {
			policy.Mode = row.Mode
			modeSet = true
		}
		if policy.GenerateDescriptions == nil && row.GenerateDescriptions != nil {
			value := *row.GenerateDescriptions
			policy.GenerateDescriptions = &value
		}
	}
	return policy, nil
}

func (i *Ingester) completeEvent(ctx context.Context, event dbfiles.Outbox) error {
	return i.files.MarkOutboxProcessed(ctx, event.ID)
}

func (i *Ingester) failEvent(ctx context.Context, event dbfiles.Outbox, cause error) error {
	message := cause.Error()
	if len(message) > maxErrorLength {
		message = message[:maxErrorLength]
	}
	if err := i.files.FailOutboxEvent(ctx, dbfiles.FailOutboxEventParams{ID: event.ID, LastError: message}); err != nil {
		return err
	}
	return cause
}
