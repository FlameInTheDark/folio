package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
	"github.com/FlameInTheDark/folio/internal/cache"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/notifications"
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
	errPolicyOff   = errors.New("AI indexing is disabled for this folder")
)

var textExtensions = map[string]struct{}{
	"txt": {}, "md": {}, "markdown": {}, "csv": {}, "tsv": {}, "json": {}, "log": {},
	"xml": {}, "yaml": {}, "yml": {}, "html": {}, "htm": {}, "css": {},
	"js": {}, "jsx": {}, "ts": {}, "tsx": {}, "go": {}, "rs": {}, "py": {},
	"java": {}, "kt": {}, "swift": {}, "c": {}, "h": {}, "cpp": {}, "hpp": {},
	"cs": {}, "rb": {}, "php": {}, "sh": {}, "sql": {}, "toml": {}, "ini": {}, "conf": {},
}

type Ingester struct {
	mu             sync.RWMutex
	pool           *pgxpool.Pool
	files          *dbfiles.Queries
	storage        storage.Storage
	embedder       llm.Embedding
	describer      llm.Describer
	vectors        vector.Storage
	queue          queue.Queue
	id             *snowflake.Node
	model          string
	embeddingDims  int
	describerModel string
	enabled        bool
	processMedia   bool
	vision         bool
	audio          bool
	pollInterval   time.Duration
	batchSize      int
	maxAttempts    int
	notifier       *notifications.Service
	archives       *archivepkg.Service
	cache          *cache.Cache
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

type pendingChunk struct {
	Input            llm.EmbedInput
	Source           string
	Page             *int32
	TimestampSeconds *float64
	StartOffset      int32
	EndOffset        int32
	Content          string
	HashContent      []byte
	Vector           []float32
	ChunkID          int64
}

type ingestFolderPolicy struct {
	Mode                 dbfiles.IngestMode
	GenerateDescriptions *bool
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

func (i *Ingester) ingestFile(ctx context.Context, data dbfiles.GetFileIngestDataRow, payloadProfileID int64, embedder llm.Embedding, model string, processMedia bool) (int, error) {
	cfg, err := i.profileConfig(ctx, data, payloadProfileID)
	if err != nil {
		return 0, err
	}
	policy, err := i.folderPolicy(ctx, data.ID)
	if err != nil {
		return 0, err
	}
	if policy.Mode == dbfiles.IngestModeOff {
		return 0, errPolicyOff
	}

	mimeType := ""
	if data.MimeType != nil {
		mimeType = *data.MimeType
	}
	fileType := search.FileType(mimeType, data.Name)
	loadRaw := func() ([]byte, error) {
		return i.storage.Get(ctx, data.S3Key)
	}
	archiveService := i.archives
	if archiveService == nil {
		archiveService = archivepkg.NewService(i.storage)
		archiveService.SetCache(i.cache)
	}
	archiveFormat := archivepkg.DetectFormat(data.Name, mimeType)

	chunks := []pendingChunk{}
	switch {
	case isOfficeFile(data.Name, mimeType):
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("office document is too large to ingest")
		}
		officeChunks, err := extractOfficeChunks(data.Name, mimeType, raw, cfg)
		if err != nil {
			return 0, err
		}
		chunks = append(chunks, officeChunks...)
	case archiveFormat != "":
		structure, err := archiveService.Structure(ctx, data.S3Key, archiveFormat)
		if err != nil {
			switch {
			case errors.Is(err, archivepkg.ErrEmpty):
				return 0, errEmpty
			case errors.Is(err, archivepkg.ErrUnsupported),
				errors.Is(err, archivepkg.ErrRangeUnsupported),
				errors.Is(err, archivepkg.ErrEncrypted),
				errors.Is(err, archivepkg.ErrMultiVolume),
				errors.Is(err, archivepkg.ErrLimitExceeded):
				return 0, errUnsupported
			default:
				return 0, fmt.Errorf("unable to read archive: %w", err)
			}
		}
		maxChars := int(cfg.MaxTextBytes)
		if maxChars <= 0 {
			maxChars = 2 << 20
		}
		text := archivepkg.TreeText(data.Name, structure, maxChars)
		if strings.TrimSpace(text) == "" {
			return 0, errEmpty
		}
		chunks = append(chunks, archiveStructureChunks(data.Name, text, cfg)...)
	case isTextFile(mimeType, data.Name):
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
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
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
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
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("audio file is too large to embed")
		}
		media, err := extractAudioMedia(ctx, data.Name, raw, cfg)
		if err != nil {
			return 0, err
		}
		for _, item := range media {
			chunks = append(chunks, pendingChunk{
				Input:            llm.EmbedInput{Text: item.Text, MediaKind: item.Kind, Media: item.Data},
				Source:           item.Source,
				Page:             item.Page,
				TimestampSeconds: item.TimestampSeconds,
				Content:          item.Content,
				HashContent:      item.HashContent,
			})
		}
	case fileType == "video":
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return 0, errors.New("video file is too large to embed")
		}
		media, err := extractVideoMedia(ctx, data.Name, raw, cfg)
		if err != nil {
			return 0, err
		}
		for _, item := range media {
			chunks = append(chunks, pendingChunk{
				Input:            llm.EmbedInput{Text: item.Text, MediaKind: item.Kind, Media: item.Data},
				Source:           item.Source,
				Page:             item.Page,
				TimestampSeconds: item.TimestampSeconds,
				Content:          item.Content,
				HashContent:      item.HashContent,
			})
		}
	case fileType == "pdf":
		raw, err := loadRaw()
		if err != nil {
			return 0, err
		}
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

	desc, descErr := i.files.GetFileDescription(ctx, data.ID)
	descExists := descErr == nil
	if descErr != nil && !errors.Is(descErr, pgx.ErrNoRows) {
		return 0, descErr
	}
	if !descExists {
		desc = dbfiles.FileDescription{NodeID: data.ID, AiStatus: "none"}
	}
	adminDescriptions := !data.DescriptionsDisabled
	hasValidAI := strings.TrimSpace(desc.AiDescription) != "" && desc.AiVersionID != nil && *desc.AiVersionID == data.VersionID && !desc.AiDismissed
	effectiveGenerate := false
	if adminDescriptions && !desc.AiDismissed {
		switch {
		case data.GenerateDescription != nil:
			effectiveGenerate = *data.GenerateDescription
		case policy.GenerateDescriptions != nil:
			effectiveGenerate = *policy.GenerateDescriptions
		default:
			effectiveGenerate = data.UserGenerateDescriptions
		}
	}
	if len(chunks) > 0 && effectiveGenerate && !hasValidAI {
		updated, _, genErr := i.generateDescription(ctx, data, chunks, cfg, desc, descExists)
		desc = updated
		if genErr != nil {
			slog.Warn("file description generation failed", slog.Int64("node_id", data.ID), slog.String("error", genErr.Error()))
		}
		hasValidAI = strings.TrimSpace(desc.AiDescription) != "" && desc.AiVersionID != nil && *desc.AiVersionID == data.VersionID && !desc.AiDismissed
	}

	if !processMedia {
		filtered := chunks[:0]
		for _, chunk := range chunks {
			if chunk.Input.MediaKind == "" {
				filtered = append(filtered, chunk)
			}
		}
		chunks = filtered
	}

	includeAI := adminDescriptions && hasValidAI && !desc.AiDismissed
	combined := combineDescriptions(desc.UserDescription, desc.AiDescription, includeAI)
	if combined != "" {
		for _, part := range splitText(combined, cfg.ChunkSize, cfg.ChunkOverlap) {
			content := part.text
			chunks = append(chunks, pendingChunk{
				Input:       llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", data.Name, content)},
				Source:      "description",
				StartOffset: part.start,
				EndOffset:   part.end,
				Content:     content,
				HashContent: []byte(content),
			})
		}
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

	if err := i.embedPendingChunks(ctx, embedder, model, chunks); err != nil {
		return 0, err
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
			"file_id":         data.ID,
			"owner_id":        data.OwnerID,
			"version_id":      data.VersionID,
			"chunk_id":        chunk.ChunkID,
			"ordinal":         int64(index),
			"source":          chunk.Source,
			"type":            fileType,
			"path":            data.Path,
			"name":            data.Name,
			"s3_key":          data.S3Key,
			"model":           model,
			"description_tag": chunk.Source == "description",
		}
		if chunk.Page != nil {
			payload["page"] = int64(*chunk.Page)
		}
		if chunk.TimestampSeconds != nil {
			payload["timestamp_seconds"] = *chunk.TimestampSeconds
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

func (i *Ingester) embedPendingChunks(ctx context.Context, embedder llm.Embedding, model string, chunks []pendingChunk) error {
	modelName, dims, cacheStore := i.embeddingCacheIdentity()
	if cacheStore == nil {
		for start := 0; start < len(chunks); start += embedBatchSize {
			end := min(start+embedBatchSize, len(chunks))
			inputs := make([]llm.EmbedInput, 0, end-start)
			for _, chunk := range chunks[start:end] {
				inputs = append(inputs, chunk.Input)
			}
			vectors, err := embedder.Embed(ctx, inputs)
			if err != nil {
				return err
			}
			if len(vectors) != len(inputs) {
				return errors.New("embedding provider returned an unexpected number of vectors")
			}
			for offset := range inputs {
				chunks[start+offset].Vector = vectors[offset]
			}
		}
		return nil
	}
	if modelName == "" {
		modelName = model
	}
	for start := 0; start < len(chunks); start += embedBatchSize {
		end := min(start+embedBatchSize, len(chunks))
		missingInputs := make([]llm.EmbedInput, 0, end-start)
		missingIndexes := make([]int, 0, end-start)
		missingKeys := make([]string, 0, end-start)
		for index := start; index < end; index++ {
			key := chunkEmbeddingKey(modelName, dims, chunks[index].Input)
			if raw, ok := cacheStore.Get(ctx, key); ok {
				if vector, ok := decodeVector(raw); ok && (dims <= 0 || len(vector) == dims) {
					chunks[index].Vector = vector
					continue
				}
			}
			missingInputs = append(missingInputs, chunks[index].Input)
			missingIndexes = append(missingIndexes, index)
			missingKeys = append(missingKeys, key)
		}
		if len(missingInputs) == 0 {
			continue
		}
		vectors, err := embedder.Embed(ctx, missingInputs)
		if err != nil {
			return err
		}
		if len(vectors) != len(missingInputs) {
			return errors.New("embedding provider returned an unexpected number of vectors")
		}
		for offset, vector := range vectors {
			chunks[missingIndexes[offset]].Vector = vector
			cacheStore.Set(ctx, missingKeys[offset], encodeVector(vector), 12*time.Hour)
		}
	}
	return nil
}

func encodeVector(vector []float32) []byte {
	raw := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(raw[index*4:], math.Float32bits(value))
	}
	return raw
}

func decodeVector(raw []byte) ([]float32, bool) {
	if len(raw) == 0 || len(raw)%4 != 0 {
		return nil, false
	}
	vector := make([]float32, len(raw)/4)
	for index := range vector {
		vector[index] = math.Float32frombits(binary.LittleEndian.Uint32(raw[index*4:]))
	}
	return vector, true
}

func chunkEmbeddingKey(model string, dims int, input llm.EmbedInput) string {
	h := sha256.New()
	_, _ = h.Write([]byte(input.Text))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(input.MediaKind))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(input.Media)
	return "embed:chunk:" + cache.HashString(model, strconv.Itoa(dims), hex.EncodeToString(h.Sum(nil)))
}

func archiveStructureChunks(name, text string, cfg ProfileConfig) []pendingChunk {
	parts := splitText(text, cfg.ChunkSize, cfg.ChunkOverlap)
	chunks := make([]pendingChunk, 0, len(parts))
	for _, part := range parts {
		content := part.text
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", name, content)},
			Source:      "archive_structure",
			StartOffset: part.start,
			EndOffset:   part.end,
			Content:     content,
			HashContent: []byte(content),
		})
	}
	return chunks
}

func combineDescriptions(userDescription, aiDescription string, includeAI bool) string {
	parts := make([]string, 0, 2)
	if value := strings.TrimSpace(userDescription); value != "" {
		parts = append(parts, "User description: "+value)
	}
	if includeAI {
		if value := strings.TrimSpace(aiDescription); value != "" {
			parts = append(parts, "AI description: "+value)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (i *Ingester) generateDescription(ctx context.Context, data dbfiles.GetFileIngestDataRow, chunks []pendingChunk, cfg ProfileConfig, desc dbfiles.FileDescription, exists bool) (dbfiles.FileDescription, bool, error) {
	describer, model, vision, audio := i.descriptionConfig()
	if describer == nil {
		err := errors.New("AI description model is unavailable")
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "skipped", Error: err.Error(), Model: model,
		})
		desc.AiStatus = "skipped"
		desc.AiError = err.Error()
		desc.AiModel = model
		return desc, exists, err
	}
	input, skippedReason := buildDescriptionInput(ctx, data, chunks, cfg, vision, audio)
	if skippedReason != "" {
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "skipped", Error: skippedReason, Model: model,
		})
		desc.AiStatus = "skipped"
		desc.AiError = skippedReason
		desc.AiModel = model
		return desc, exists, errors.New(skippedReason)
	}
	_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
		NodeID: data.ID, Status: "processing", Error: "", Model: model,
	})
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	text, err := describer.Describe(callCtx, input)
	if err != nil {
		message := err.Error()
		if len(message) > maxErrorLength {
			message = message[:maxErrorLength]
		}
		_ = i.files.SetAIDescriptionStatus(ctx, dbfiles.SetAIDescriptionStatusParams{
			NodeID: data.ID, Status: "failed", Error: message, Model: model,
		})
		desc.AiStatus = "failed"
		desc.AiError = message
		desc.AiModel = model
		return desc, exists, err
	}
	text = strings.TrimSpace(text)
	if len(text) > 4000 {
		text = string([]rune(text)[:4000])
	}
	if err := i.files.SetAIDescription(ctx, dbfiles.SetAIDescriptionParams{
		NodeID: data.ID, Text: text, Status: "ready", Error: "", Model: model, VersionID: data.VersionID,
	}); err != nil {
		return desc, exists, err
	}
	desc.AiDescription = text
	desc.AiStatus = "ready"
	desc.AiError = ""
	desc.AiModel = model
	desc.AiVersionID = &data.VersionID
	desc.AiEdited = false
	desc.AiDismissed = false
	return desc, true, nil
}

func buildDescriptionInput(ctx context.Context, data dbfiles.GetFileIngestDataRow, chunks []pendingChunk, cfg ProfileConfig, vision, audio bool) (llm.DescriptionInput, string) {
	mimeType := ""
	if data.MimeType != nil {
		mimeType = *data.MimeType
	}
	input := llm.DescriptionInput{FileName: data.Name, MimeType: mimeType}
	var text strings.Builder
	images := make([][]byte, 0, 4)
	totalImageBytes := 0
	var audioBytes []byte
	for _, chunk := range chunks {
		switch chunk.Input.MediaKind {
		case "image":
			if !vision || len(images) >= 4 || len(chunk.Input.Media) == 0 {
				continue
			}
			if totalImageBytes+len(chunk.Input.Media) > 12<<20 {
				continue
			}
			totalImageBytes += len(chunk.Input.Media)
			images = append(images, chunk.Input.Media)
		case "audio":
			if audio && len(audioBytes) == 0 && len(chunk.Input.Media) > 0 {
				audioBytes = chunk.Input.Media
			}
		default:
			if strings.TrimSpace(chunk.Content) != "" && text.Len() < 8000 {
				if text.Len() > 0 {
					text.WriteString("\n")
				}
				text.WriteString(chunk.Content)
			}
		}
	}
	input.Text = text.String()
	if len(input.Text) > 8000 {
		input.Text = input.Text[:8000]
	}
	input.Images = images
	if len(audioBytes) > 0 {
		wav, err := transcodeAudioForDescription(ctx, audioBytes, cfg.VideoAudioSeconds)
		if err == nil && len(wav) > 0 && len(wav) <= 12<<20 {
			input.Audio = wav
			input.AudioMime = "audio/wav"
		}
	}
	hasMedia := len(input.Images) > 0 || len(input.Audio) > 0
	if strings.TrimSpace(input.Text) == "" && !hasMedia {
		if len(chunks) > 0 && (!vision || !audio) {
			return input, "chat model does not support the required media capabilities for this file"
		}
		return input, "no describable content found in this file"
	}
	return input, ""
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
