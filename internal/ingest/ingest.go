package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/FlameInTheDark/folio/internal/vector"
)

const (
	defaultPollInterval = 5 * time.Second
	defaultBatchSize    = 20
	defaultMaxAttempts  = 10
	embedBatchSize      = 8
	maxErrorLength      = 1000
)

var (
	errUnsupported = errors.New("file type is not supported for embedding")
	errEmpty       = errors.New("file has no embeddable content")
)

var textExtensions = map[string]struct{}{
	"txt": {}, "md": {}, "markdown": {}, "csv": {}, "tsv": {}, "json": {}, "log": {},
	"xml": {}, "yaml": {}, "yml": {}, "html": {}, "htm": {}, "css": {},
	"js": {}, "jsx": {}, "ts": {}, "tsx": {}, "go": {}, "rs": {}, "py": {},
	"java": {}, "kt": {}, "swift": {}, "c": {}, "h": {}, "cpp": {}, "hpp": {},
	"cs": {}, "rb": {}, "php": {}, "sh": {}, "sql": {}, "toml": {}, "ini": {}, "conf": {},
}

type Ingester struct {
	mu           sync.RWMutex
	pool         *pgxpool.Pool
	files        *dbfiles.Queries
	storage      storage.Storage
	embedder     llm.Embedding
	vectors      vector.Storage
	queue        queue.Queue
	id           *snowflake.Node
	model        string
	enabled      bool
	processMedia bool
	pollInterval time.Duration
	batchSize    int
	maxAttempts  int
}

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
	}
}

func (i *Ingester) UpdateRuntime(embedder llm.Embedding, model string, enabled, processMedia bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.embedder = embedder
	if strings.TrimSpace(model) != "" {
		i.model = model
	}
	i.enabled = enabled
	i.processMedia = processMedia
}

func (i *Ingester) runtimeConfig() (llm.Embedding, string, bool, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.embedder, i.model, i.enabled, i.processMedia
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

type fileIngestPayload struct {
	NodeID    int64 `json:"node_id"`
	OwnerID   int64 `json:"owner_id"`
	VersionID int64 `json:"version_id"`
	ProfileID int64 `json:"profile_id"`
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
		case errors.Is(err, errUnsupported), errors.Is(err, errEmpty):
			if err := i.vectors.Delete(ctx, data.OwnerID, data.ID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			if err := i.files.DeleteChunksForFile(ctx, data.ID); err != nil {
				return i.failEvent(ctx, event, err)
			}
			_ = i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
				ID:     data.VersionID,
				Status: dbfiles.IndexStatusSkipped,
			})
			return i.completeEvent(ctx, event)
		default:
			_ = i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
				ID:     data.VersionID,
				Status: dbfiles.IndexStatusFailed,
			})
			return i.failEvent(ctx, event, err)
		}
	}
	if count == 0 {
		_ = i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
			ID:     data.VersionID,
			Status: dbfiles.IndexStatusSkipped,
		})
		return i.completeEvent(ctx, event)
	}
	if err := i.files.SetFileVersionIndexStatus(ctx, dbfiles.SetFileVersionIndexStatusParams{
		ID:     data.VersionID,
		Status: dbfiles.IndexStatusIndexed,
	}); err != nil {
		return i.failEvent(ctx, event, err)
	}
	return i.completeEvent(ctx, event)
}

type pendingChunk struct {
	Input       llm.EmbedInput
	Source      string
	Page        *int32
	StartOffset int32
	EndOffset   int32
	Content     string
	HashContent []byte
	Vector      []float32
	ChunkID     int64
}

func (i *Ingester) ingestFile(ctx context.Context, data dbfiles.GetFileIngestDataRow, payloadProfileID int64, embedder llm.Embedding, model string, processMedia bool) (int, error) {
	cfg, err := i.profileConfig(ctx, data, payloadProfileID)
	if err != nil {
		return 0, err
	}

	mimeType := ""
	if data.MimeType != nil {
		mimeType = *data.MimeType
	}
	fileType := search.FileType(mimeType, data.Name)

	raw, err := i.storage.Get(ctx, data.S3Key)
	if err != nil {
		return 0, err
	}

	if !processMedia && (fileType == "image" || fileType == "audio" || fileType == "video") {
		return 0, errUnsupported
	}
	chunks := []pendingChunk{}
	switch {
	case isTextFile(mimeType, data.Name):
		if int64(len(raw)) > cfg.MaxTextBytes {
			raw = raw[:cfg.MaxTextBytes]
		}
		text := strings.ToValidUTF8(string(raw), "")
		text = strings.ReplaceAll(text, "\x00", "")
		for _, part := range splitText(text, cfg.ChunkSize, cfg.ChunkOverlap) {
			content := part.text
			inputText := fmt.Sprintf("title: %s | text: %s", data.Name, content)
			chunks = append(chunks, pendingChunk{
				Input:       llm.EmbedInput{Text: inputText},
				Source:      "text",
				StartOffset: part.start,
				EndOffset:   part.end,
				Content:     content,
				HashContent: []byte(content),
			})
		}
	case fileType == "image":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("image is too large to embed")
		}
		text := fmt.Sprintf("title: %s | text: image", data.Name)
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: text, MediaKind: "image", Media: raw},
			Source:      "image",
			Content:     text,
			HashContent: raw,
		})
	case fileType == "audio":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("audio file is too large to embed")
		}
		text := fmt.Sprintf("title: %s | text: audio", data.Name)
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: text, MediaKind: "audio", Media: raw},
			Source:      "audio",
			Content:     text,
			HashContent: raw,
		})
	case fileType == "video":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("video file is too large to embed")
		}
		media, err := extractVideoMedia(ctx, data.Name, raw, cfg)
		if err != nil {
			return 0, err
		}
		for _, item := range media {
			chunks = append(chunks, pendingChunk{
				Input:       llm.EmbedInput{Text: item.Text, MediaKind: item.Kind, Media: item.Data},
				Source:      item.Source,
				Page:        item.Page,
				Content:     item.Content,
				HashContent: item.HashContent,
			})
		}
	case fileType == "pdf":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("pdf file is too large to embed")
		}
		pdfChunks, err := extractPDFChunks(ctx, data.Name, raw, cfg, processMedia)
		if err != nil {
			return 0, err
		}
		chunks = append(chunks, pdfChunks...)
	default:
		return 0, errUnsupported
	}

	if len(chunks) == 0 {
		if err := i.replaceChunks(ctx, data, nil, model); err != nil {
			return 0, err
		}
		if err := i.vectors.Delete(ctx, data.OwnerID, data.ID); err != nil {
			return 0, err
		}
		return 0, nil
	}

	for start := 0; start < len(chunks); start += embedBatchSize {
		end := min(start+embedBatchSize, len(chunks))
		inputs := make([]llm.EmbedInput, 0, end-start)
		for _, chunk := range chunks[start:end] {
			inputs = append(inputs, chunk.Input)
		}
		vectors, err := embedder.Embed(ctx, inputs)
		if err != nil {
			return 0, err
		}
		if len(vectors) != len(inputs) {
			return 0, errors.New("embedding provider returned an unexpected number of vectors")
		}
		for offset := range inputs {
			chunks[start+offset].Vector = vectors[offset]
		}
	}

	for index := range chunks {
		chunks[index].ChunkID = i.id.Generate().Int64()
	}
	if err := i.replaceChunks(ctx, data, chunks, model); err != nil {
		return 0, err
	}

	if err := i.vectors.Delete(ctx, data.OwnerID, data.ID); err != nil {
		return 0, err
	}
	points := make([]vector.Points, 0, len(chunks))
	for index, chunk := range chunks {
		payload := map[string]any{
			"file_id":    data.ID,
			"owner_id":   data.OwnerID,
			"version_id": data.VersionID,
			"chunk_id":   chunk.ChunkID,
			"ordinal":    int64(index),
			"source":     chunk.Source,
			"type":       fileType,
			"path":       data.Path,
			"name":       data.Name,
			"s3_key":     data.S3Key,
		}
		if chunk.Page != nil {
			payload["page"] = int64(*chunk.Page)
		}
		points = append(points, vector.Points{
			ID:      chunkPointID(chunk.ChunkID),
			Vectors: chunk.Vector,
			Payload: payload,
		})
	}
	if err := i.vectors.Upsert(ctx, points); err != nil {
		return 0, err
	}
	return len(chunks), nil
}

func (i *Ingester) profileConfig(ctx context.Context, data dbfiles.GetFileIngestDataRow, payloadProfileID int64) (ProfileConfig, error) {
	profileID := payloadProfileID
	if data.IngestProfileID != nil && *data.IngestProfileID > 0 {
		profileID = *data.IngestProfileID
	}
	if profileID <= 0 {
		profile, err := i.files.EnsureDefaultIngestProfile(ctx, dbfiles.EnsureDefaultIngestProfileParams{
			OwnerID: data.OwnerID,
			Config:  DefaultProfileConfigJSON(),
		})
		if err != nil {
			return ProfileConfig{}, err
		}
		return parseProfileConfig(profile.Config), nil
	}
	profile, err := i.files.GetIngestProfile(ctx, profileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return defaultProfileConfig, nil
		}
		return ProfileConfig{}, err
	}
	return parseProfileConfig(profile.Config), nil
}

func (i *Ingester) replaceChunks(ctx context.Context, data dbfiles.GetFileIngestDataRow, chunks []pendingChunk, model string) error {
	return pgx.BeginFunc(ctx, i.pool, func(tx pgx.Tx) error {
		q := i.files.WithTx(tx)
		if err := q.DeleteChunksForFile(ctx, data.ID); err != nil {
			return err
		}
		if len(chunks) == 0 {
			return nil
		}
		for index, chunk := range chunks {
			sum := sha256.Sum256(append([]byte(chunk.Source+":"), chunk.HashContent...))
			if _, err := q.InsertChunk(ctx, dbfiles.InsertChunkParams{
				ID:             chunk.ChunkID,
				VersionID:      data.VersionID,
				Ordinal:        int32(index),
				Page:           chunk.Page,
				StartOffset:    chunk.StartOffset,
				EndOffset:      chunk.EndOffset,
				Hash:           hex.EncodeToString(sum[:]),
				EmbeddingModel: model,
				Content:        chunk.Content,
			}); err != nil {
				return err
			}
		}
		return nil
	})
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

type textPart struct {
	text  string
	start int32
	end   int32
}

func splitText(text string, size, overlap int) []textPart {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	if size <= 0 {
		size = defaultProfileConfig.ChunkSize
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}
	parts := make([]textPart, 0, (len(runes)+size-1)/max(1, size-overlap))
	for start := 0; start < len(runes); start += size - overlap {
		end := min(start+size, len(runes))
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			parts = append(parts, textPart{text: chunk, start: int32(start), end: int32(end)})
		}
		if end >= len(runes) {
			break
		}
	}
	return parts
}

func isTextFile(mimeType, name string) bool {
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

func chunkPointID(chunkID int64) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("folio:chunk:"+strconv.FormatInt(chunkID, 10))).String()
}
