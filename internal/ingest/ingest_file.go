package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/vector"
	"github.com/jackc/pgx/v5"

	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
)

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
