package filesearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/FlameInTheDark/folio/internal/cache"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/llm"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/vector"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	queryEmbeddingTTL = time.Hour
	searchResultTTL   = 20 * time.Second
)

var (
	ErrBadRequest           = errors.New("bad request")
	ErrFolderNotFound       = errors.New("folder not found")
	ErrInvalidFolder        = errors.New("invalid folder")
	ErrFolderNotAllowed     = errors.New("folder is not accessible")
	ErrUnableToGetFolder    = errors.New("unable to get folder")
	ErrFileNotFound         = errors.New("file not found")
	ErrFileNotAllowed       = errors.New("file is not accessible")
	ErrAIUnavailable        = errors.New("AI search is unavailable")
	ErrUnableToEmbed        = errors.New("unable to embed search query")
	ErrUnableToSearch       = errors.New("unable to search files")
	ErrReferenceUnsupported = errors.New("reference file type is not supported")
	ErrReferenceEmpty       = errors.New("reference file has no embeddable content")
	ErrReferenceInvalid     = errors.New("reference file could not be read")
)

type ReferenceFile struct {
	Name     string
	MimeType string
	Data     []byte
}

type Request struct {
	UserID    int64
	Query     string
	Reference *ReferenceFile
	FolderID  *int64
	FileID    *int64
	Limit     int
}

type File struct {
	ID               int64
	Name             string
	FileType         string
	Extension        string
	MimeType         string
	SizeBytes        int64
	IndexStatus      string
	UploadedAt       time.Time
	Score            float64
	TimestampSeconds *float64
	ChunkIDs         []int64
}

type Result struct {
	Items  []File
	Total  int64
	TookMS int64
}

type Chunk struct {
	FileID      int64
	FileName    string
	FileType    string
	Extension   string
	MimeType    string
	SizeBytes   int64
	IndexStatus string
	UploadedAt  time.Time
	ChunkID     int64
	Ordinal     int
	Page        *int32
	Content     string
	Score       float64
}

type RetrieveResult struct {
	Items  []Chunk
	Total  int
	TookMS int64
}

type Service struct {
	mu             sync.RWMutex
	nodes          *nodes.Queries
	files          *dbfiles.Queries
	embedder       llm.Embedding
	vectors        vector.Storage
	minScore       float64
	scoreRatio     float64
	enabled        bool
	processMedia   bool
	cache          *cache.Cache
	embeddingModel string
	embeddingDims  int
}

func New(
	pool *pgxpool.Pool,
	embedder llm.Embedding,
	vectors vector.Storage,
	minScore float64,
	scoreRatio float64,
) *Service {
	if minScore < 0 {
		minScore = 0
	}
	if scoreRatio <= 0 || scoreRatio > 1 {
		scoreRatio = 0.94
	}
	return &Service{
		nodes:        nodes.New(pool),
		files:        dbfiles.New(pool),
		embedder:     embedder,
		vectors:      vectors,
		minScore:     minScore,
		scoreRatio:   scoreRatio,
		enabled:      true,
		processMedia: true,
	}
}

func (s *Service) SetEmbedding(embedder llm.Embedding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.embedder = embedder
}

func (s *Service) SetEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = enabled
}

func (s *Service) SetProcessMedia(processMedia bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processMedia = processMedia
}

func (s *Service) SetThresholds(minScore, scoreRatio float64) {
	if minScore < 0 {
		minScore = 0
	}
	if scoreRatio <= 0 || scoreRatio > 1 {
		scoreRatio = 0.94
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.minScore = minScore
	s.scoreRatio = scoreRatio
}

func (s *Service) SetCache(c *cache.Cache) {
	if s != nil {
		s.mu.Lock()
		s.cache = c
		s.mu.Unlock()
	}
}

func (s *Service) SetEmbeddingConfig(model string, dims int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.embeddingModel = model
	s.embeddingDims = dims
	s.mu.Unlock()
}

func (s *Service) embeddingIdentity() (string, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.embeddingModel, s.embeddingDims
}

func (s *Service) embedInputs(ctx context.Context, embedder llm.Embedding, inputs []llm.EmbedInput) ([][]float32, error) {
	model, dims := s.embeddingIdentity()
	cacheStore := s.cache
	if cacheStore == nil {
		return embedder.Embed(ctx, inputs)
	}
	h := sha256.New()
	for _, input := range inputs {
		_, _ = h.Write([]byte(input.Text))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(input.MediaKind))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(input.Media)
		_, _ = h.Write([]byte{0})
	}
	key := "embed:inputs:" + cache.HashString(model, strconv.Itoa(dims), hex.EncodeToString(h.Sum(nil)))
	return cache.GetOrLoad(ctx, cacheStore, key, queryEmbeddingTTL, func(ctx context.Context) ([][]float32, error) {
		return embedder.Embed(ctx, inputs)
	})
}

func requestCacheHash(req Request) string {
	h := sha256.New()
	write := func(value string) { _, _ = h.Write([]byte(value)); _, _ = h.Write([]byte{0}) }
	write(req.Query)
	write(strconv.Itoa(req.Limit))
	if req.FolderID != nil {
		write(fmt.Sprintf("folder:%d", *req.FolderID))
	}
	if req.FileID != nil {
		write(fmt.Sprintf("file:%d", *req.FileID))
	}
	if req.Reference != nil {
		write(req.Reference.Name)
		write(req.Reference.MimeType)
		_, _ = h.Write(req.Reference.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) runtimeConfig() (llm.Embedding, vector.Storage, float64, float64, bool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.embedder, s.vectors, s.minScore, s.scoreRatio, s.enabled, s.processMedia
}

func (s *Service) Available() bool {
	if s == nil {
		return false
	}
	embedder, vectors, _, _, enabled, _ := s.runtimeConfig()
	return enabled && embedder != nil && vectors != nil
}

func (s *Service) Search(ctx context.Context, req Request) (Result, error) {
	if s == nil {
		return Result{}, ErrAIUnavailable
	}
	s.mu.RLock()
	cacheStore := s.cache
	s.mu.RUnlock()
	if cacheStore == nil {
		return s.searchUncached(ctx, req)
	}
	version := cacheStore.Version(ctx, cache.SearchIndexVersionKey)
	key := fmt.Sprintf("search:result:%d:%d:%d:%s", version, req.UserID, req.Limit, requestCacheHash(req))
	return cache.GetOrLoad(ctx, cacheStore, key, searchResultTTL, func(ctx context.Context) (Result, error) {
		return s.searchUncached(ctx, req)
	})
}

func (s *Service) searchUncached(ctx context.Context, req Request) (Result, error) {
	started := time.Now()
	if s == nil {
		return Result{}, ErrAIUnavailable
	}
	embedder, vectorsStore, minScore, scoreRatio, enabled, processMedia := s.runtimeConfig()
	if !enabled || embedder == nil || vectorsStore == nil {
		return Result{}, ErrAIUnavailable
	}
	text := strings.TrimSpace(req.Query)
	if text == "" && req.Reference == nil {
		return Result{}, ErrBadRequest
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	scope, err := s.resolveScope(ctx, req)
	if err != nil {
		return Result{}, err
	}
	if scope.empty {
		return Result{Items: []File{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}
	ownerID := scope.ownerID
	pathPrefix := scope.pathPrefix
	fileID := scope.fileID
	fileIDs := scope.fileIDs

	queryVectors := make([][]float32, 0, 5)
	if text != "" {
		queryText := "task: search result | query: " + text
		vectors, embedErr := s.embedInputs(ctx, embedder, []llm.EmbedInput{{Text: queryText}})
		if embedErr != nil || len(vectors) == 0 {
			return Result{}, ErrUnableToEmbed
		}
		queryVectors = append(queryVectors, vectors[0])
	}
	if req.Reference != nil {
		if len(req.Reference.Data) == 0 {
			return Result{}, ErrReferenceInvalid
		}
		inputs, extractErr := ingest.ReferenceEmbeddingInputs(ctx, req.Reference.Name, req.Reference.MimeType, req.Reference.Data, processMedia)
		if extractErr != nil {
			switch {
			case errors.Is(extractErr, ingest.ErrUnsupportedFile):
				return Result{}, ErrReferenceUnsupported
			case errors.Is(extractErr, ingest.ErrEmptyFile):
				return Result{}, ErrReferenceEmpty
			default:
				return Result{}, ErrReferenceInvalid
			}
		}
		vectors, embedErr := s.embedInputs(ctx, embedder, inputs)
		if embedErr != nil || len(vectors) != len(inputs) || len(vectors) == 0 {
			return Result{}, ErrUnableToEmbed
		}
		queryVectors = append(queryVectors, vectors...)
	}
	if len(queryVectors) == 0 {
		return Result{}, ErrUnableToEmbed
	}

	topK := uint64(max(50, limit*10))
	if topK > 200 {
		topK = 200
	}
	type hitKey struct {
		fileID    int64
		versionID int64
		chunkID   int64
	}
	merged := make(map[hitKey]vector.QueryResult)
	for _, queryVector := range queryVectors {
		hits, queryErr := vectorsStore.Query(ctx, vector.Query{
			OwnerID: ownerID,
			FileID:  fileID,
			FileIDs: fileIDs,
			Vector:  queryVector,
			Limit:   topK,
		})
		if queryErr != nil {
			return Result{}, ErrUnableToSearch
		}
		for _, hit := range hits {
			key := hitKey{fileID: hit.FileID, versionID: hit.VersionID, chunkID: hit.ChunkID}
			if existing, ok := merged[key]; !ok || hit.Score > existing.Score {
				merged[key] = hit
			}
		}
	}
	if len(merged) == 0 {
		return Result{Items: []File{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}
	hits := make([]vector.QueryResult, 0, len(merged))
	for _, hit := range merged {
		hits = append(hits, hit)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})

	ids := make([]int64, 0, len(hits))
	seenIDs := make(map[int64]struct{}, len(hits))
	for _, hit := range hits {
		if _, ok := seenIDs[hit.FileID]; ok {
			continue
		}
		seenIDs[hit.FileID] = struct{}{}
		ids = append(ids, hit.FileID)
	}
	rows, err := s.nodes.GetOwnedActiveFilesByIDs(ctx, nodes.GetOwnedActiveFilesByIDsParams{
		Ids:     ids,
		OwnerID: ownerID,
	})
	if err != nil {
		return Result{}, ErrUnableToSearch
	}
	byID := make(map[int64]nodes.GetOwnedActiveFilesByIDsRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}

	candidates := make([]File, 0, min(len(hits), 100))
	candidateIndex := make(map[int64]int, min(len(hits), 100))
	candidateTimestampPriority := make(map[int64]int, min(len(hits), 100))
	chunksByFile := make(map[int64][]int64, min(len(hits), 100))
	for _, hit := range hits {
		row, ok := byID[hit.FileID]
		if !ok || row.CurrentVersionID == nil {
			continue
		}
		if hit.VersionID != 0 && *row.CurrentVersionID != hit.VersionID {
			continue
		}
		if pathPrefix != "" && !strings.HasPrefix(row.Path, pathPrefix) && row.Path != strings.TrimSuffix(pathPrefix, ".") {
			continue
		}
		if fileID != nil && row.ID != *fileID {
			continue
		}
		if hit.ChunkID != 0 {
			chunks := chunksByFile[hit.FileID]
			if len(chunks) < 5 && !containsInt64(chunks, hit.ChunkID) {
				chunksByFile[hit.FileID] = append(chunksByFile[hit.FileID], hit.ChunkID)
			}
		}
		timestampPriority := 0
		if hit.TimestampSeconds != nil {
			timestampPriority = 1
			if hit.Source == "video_frame" {
				timestampPriority = 2
			}
		}
		if index, exists := candidateIndex[hit.FileID]; exists {
			if timestampPriority > candidateTimestampPriority[hit.FileID] {
				value := *hit.TimestampSeconds
				candidates[index].TimestampSeconds = &value
				candidateTimestampPriority[hit.FileID] = timestampPriority
			}
			continue
		}
		mimeType := ""
		if row.MimeType != nil {
			mimeType = *row.MimeType
		}
		size := int64(0)
		if row.SizeBytes != nil {
			size = *row.SizeBytes
		}
		var timestamp *float64
		if hit.TimestampSeconds != nil {
			value := *hit.TimestampSeconds
			timestamp = &value
		}
		candidateTimestampPriority[hit.FileID] = timestampPriority
		candidateIndex[hit.FileID] = len(candidates)
		candidates = append(candidates, File{
			ID:               row.ID,
			Name:             row.Name,
			FileType:         searchengine.FileType(mimeType, row.Name),
			Extension:        searchengine.Extension(row.Name),
			MimeType:         mimeType,
			SizeBytes:        size,
			IndexStatus:      row.IndexStatus,
			UploadedAt:       row.ModifiedAt.Time,
			Score:            hit.Score,
			TimestampSeconds: timestamp,
		})
	}
	if len(candidates) == 0 {
		return Result{Items: []File{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}
	topScore := candidates[0].Score
	for _, candidate := range candidates[1:] {
		if candidate.Score > topScore {
			topScore = candidate.Score
		}
	}
	cutoff := topScore * scoreRatio
	if cutoff < minScore {
		cutoff = minScore
	}
	items := make([]File, 0, min(limit, len(candidates)))
	matched := 0
	for _, candidate := range candidates {
		if candidate.Score < cutoff {
			continue
		}
		matched++
		if len(items) < limit {
			candidate.ChunkIDs = chunksByFile[candidate.ID]
			items = append(items, candidate)
		}
	}
	return Result{
		Items:  items,
		Total:  int64(matched),
		TookMS: time.Since(started).Milliseconds(),
	}, nil
}

type searchScope struct {
	ownerID    int64
	pathPrefix string
	fileID     *int64
	fileIDs    []int64
	empty      bool
}

func (s *Service) resolveScope(ctx context.Context, req Request) (searchScope, error) {
	scope := searchScope{ownerID: req.UserID}
	if req.FileID != nil {
		id := *req.FileID
		if id <= 0 {
			return scope, ErrBadRequest
		}
		node, err := s.nodes.GetNode(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return scope, ErrFileNotFound
			}
			return scope, ErrUnableToSearch
		}
		if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
			return scope, ErrBadRequest
		}
		allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: id, UserID: req.UserID})
		if err != nil {
			return scope, ErrUnableToSearch
		}
		if !allowed {
			return scope, ErrFileNotAllowed
		}
		scope.ownerID = node.OwnerID
		scope.fileID = &id
	}

	if req.FolderID != nil {
		folderID := *req.FolderID
		if folderID <= 0 {
			return scope, ErrBadRequest
		}
		folder, err := s.nodes.GetNode(ctx, folderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return scope, ErrFolderNotFound
			}
			return scope, ErrUnableToGetFolder
		}
		if folder.DeletedAt.Valid || folder.Kind == nodes.NodeKindFile {
			return scope, ErrInvalidFolder
		}
		allowed, err := s.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: folderID, UserID: req.UserID})
		if err != nil {
			return scope, ErrUnableToGetFolder
		}
		if !allowed {
			return scope, ErrFolderNotAllowed
		}
		scope.ownerID = folder.OwnerID
		scope.pathPrefix = folder.Path + "."
		rows, err := s.nodes.ListSubtreeFileIDs(ctx, folder.Path)
		if err != nil {
			return scope, ErrUnableToSearch
		}
		if len(rows) == 0 {
			scope.empty = true
			return scope, nil
		}
		scope.fileIDs = rows
	}
	return scope, nil
}

// Retrieve returns the most relevant indexed passages for a chat/RAG request.
// It uses semantic vector retrieval with a small lexical boost, verifies the
// current file version and ACLs, and keeps multiple passages from the same
// file so answers can be grounded in complete context.
func (s *Service) Retrieve(ctx context.Context, req Request) (RetrieveResult, error) {
	if s == nil {
		return RetrieveResult{}, ErrAIUnavailable
	}
	s.mu.RLock()
	cacheStore := s.cache
	s.mu.RUnlock()
	if cacheStore == nil {
		return s.retrieveUncached(ctx, req)
	}
	version := cacheStore.Version(ctx, cache.SearchIndexVersionKey)
	key := fmt.Sprintf("search:retrieve:%d:%d:%d:%s", version, req.UserID, req.Limit, requestCacheHash(req))
	return cache.GetOrLoad(ctx, cacheStore, key, searchResultTTL, func(ctx context.Context) (RetrieveResult, error) {
		return s.retrieveUncached(ctx, req)
	})
}

func (s *Service) retrieveUncached(ctx context.Context, req Request) (RetrieveResult, error) {
	started := time.Now()
	if s == nil {
		return RetrieveResult{}, ErrAIUnavailable
	}
	embedder, vectorsStore, minScore, _, enabled, _ := s.runtimeConfig()
	if !enabled || embedder == nil || vectorsStore == nil {
		return RetrieveResult{}, ErrAIUnavailable
	}
	text := strings.TrimSpace(req.Query)
	if text == "" {
		return RetrieveResult{}, ErrBadRequest
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	scope, err := s.resolveScope(ctx, req)
	if err != nil {
		return RetrieveResult{}, err
	}
	if scope.empty {
		return RetrieveResult{Items: []Chunk{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}

	queryVectors, err := s.embedInputs(ctx, embedder, []llm.EmbedInput{{Text: "task: search result | query: " + text}})
	if err != nil || len(queryVectors) == 0 {
		return RetrieveResult{}, ErrUnableToEmbed
	}
	topK := uint64(min(200, max(80, limit*12)))
	hits, err := vectorsStore.Query(ctx, vector.Query{
		OwnerID: scope.ownerID,
		FileID:  scope.fileID,
		FileIDs: scope.fileIDs,
		Vector:  queryVectors[0],
		Limit:   topK,
	})
	if err != nil {
		return RetrieveResult{}, ErrUnableToSearch
	}
	if len(hits) == 0 {
		return RetrieveResult{Items: []Chunk{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}

	type candidateHit struct {
		fileID    int64
		versionID int64
		chunkID   int64
		score     float64
	}
	seenChunks := map[int64]bool{}
	candidates := make([]candidateHit, 0, min(len(hits), 120))
	fileIDs := make([]int64, 0, 16)
	seenFiles := map[int64]bool{}
	for _, hit := range hits {
		if hit.ChunkID == 0 || hit.Score < minScore || seenChunks[hit.ChunkID] {
			continue
		}
		seenChunks[hit.ChunkID] = true
		candidates = append(candidates, candidateHit{
			fileID: hit.FileID, versionID: hit.VersionID, chunkID: hit.ChunkID, score: hit.Score,
		})
		if !seenFiles[hit.FileID] {
			seenFiles[hit.FileID] = true
			fileIDs = append(fileIDs, hit.FileID)
		}
		if len(candidates) >= 120 {
			break
		}
	}
	if len(candidates) == 0 || len(fileIDs) == 0 {
		return RetrieveResult{Items: []Chunk{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}

	rows, err := s.nodes.GetOwnedActiveFilesByIDs(ctx, nodes.GetOwnedActiveFilesByIDsParams{
		Ids:     fileIDs,
		OwnerID: scope.ownerID,
	})
	if err != nil {
		return RetrieveResult{}, ErrUnableToSearch
	}
	filesByID := make(map[int64]nodes.GetOwnedActiveFilesByIDsRow, len(rows))
	for _, row := range rows {
		filesByID[row.ID] = row
	}

	valid := make([]candidateHit, 0, len(candidates))
	chunkIDs := make([]int64, 0, len(candidates))
	for _, hit := range candidates {
		row, ok := filesByID[hit.fileID]
		if !ok || row.CurrentVersionID == nil {
			continue
		}
		if hit.versionID != 0 && *row.CurrentVersionID != hit.versionID {
			continue
		}
		if scope.pathPrefix != "" && !strings.HasPrefix(row.Path, scope.pathPrefix) && row.Path != strings.TrimSuffix(scope.pathPrefix, ".") {
			continue
		}
		if scope.fileID != nil && row.ID != *scope.fileID {
			continue
		}
		valid = append(valid, hit)
		chunkIDs = append(chunkIDs, hit.chunkID)
	}
	if len(valid) == 0 {
		return RetrieveResult{Items: []Chunk{}, Total: 0, TookMS: time.Since(started).Milliseconds()}, nil
	}

	chunkRows, err := s.files.GetChunksByIDs(ctx, chunkIDs)
	if err != nil {
		return RetrieveResult{}, ErrUnableToSearch
	}
	chunksByID := make(map[int64]dbfiles.GetChunksByIDsRow, len(chunkRows))
	for _, row := range chunkRows {
		chunksByID[row.ID] = row
	}

	terms := retrievalTerms(text)
	type scoredChunk struct {
		chunk Chunk
		score float64
	}
	scored := make([]scoredChunk, 0, len(valid))
	for _, hit := range valid {
		fileRow := filesByID[hit.fileID]
		chunkRow, ok := chunksByID[hit.chunkID]
		if !ok || fileRow.CurrentVersionID == nil || chunkRow.VersionID != *fileRow.CurrentVersionID {
			continue
		}
		if strings.TrimSpace(chunkRow.Content) == "" {
			continue
		}
		mimeType := ""
		if fileRow.MimeType != nil {
			mimeType = *fileRow.MimeType
		}
		size := int64(0)
		if fileRow.SizeBytes != nil {
			size = *fileRow.SizeBytes
		}
		score := hit.score + lexicalBoost(terms, fileRow.Name, chunkRow.Content)
		scored = append(scored, scoredChunk{
			score: score,
			chunk: Chunk{
				FileID:      fileRow.ID,
				FileName:    fileRow.Name,
				FileType:    searchengine.FileType(mimeType, fileRow.Name),
				Extension:   searchengine.Extension(fileRow.Name),
				MimeType:    mimeType,
				SizeBytes:   size,
				IndexStatus: fileRow.IndexStatus,
				UploadedAt:  fileRow.ModifiedAt.Time,
				ChunkID:     chunkRow.ID,
				Ordinal:     int(chunkRow.Ordinal),
				Page:        chunkRow.Page,
				Content:     chunkRow.Content,
				Score:       score,
			},
		})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].chunk.FileID != scored[j].chunk.FileID {
			return scored[i].chunk.FileID < scored[j].chunk.FileID
		}
		return scored[i].chunk.Ordinal < scored[j].chunk.Ordinal
	})

	items := make([]Chunk, 0, min(limit, len(scored)))
	for _, item := range scored {
		if len(items) >= limit {
			break
		}
		items = append(items, item.chunk)
	}
	return RetrieveResult{
		Items:  items,
		Total:  len(scored),
		TookMS: time.Since(started).Milliseconds(),
	}, nil
}

var retrievalStopwords = map[string]struct{}{
	"a": {}, "about": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "by": {},
	"can": {}, "do": {}, "does": {}, "file": {}, "files": {}, "find": {}, "for": {}, "from": {},
	"has": {}, "have": {}, "how": {}, "in": {}, "is": {}, "it": {}, "me": {}, "my": {}, "of": {},
	"on": {}, "or": {}, "please": {}, "say": {}, "show": {}, "tell": {}, "that": {}, "the": {},
	"this": {}, "to": {}, "what": {}, "when": {}, "where": {}, "which": {}, "who": {}, "why": {},
	"with": {}, "you": {}, "your": {},
}

func retrievalTerms(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := map[string]bool{}
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		if len([]rune(field)) < 2 || seen[field] {
			continue
		}
		if _, stop := retrievalStopwords[field]; stop {
			continue
		}
		seen[field] = true
		terms = append(terms, field)
	}
	return terms
}

func lexicalBoost(terms []string, name, content string) float64 {
	if len(terms) == 0 {
		return 0
	}
	haystack := strings.ToLower(name + "\n" + content)
	matched := 0
	for _, term := range terms {
		if strings.Contains(haystack, term) {
			matched++
		}
	}
	if matched == 0 {
		return 0
	}
	return 0.12 * float64(matched) / float64(len(terms))
}

func containsInt64(values []int64, needle int64) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}
