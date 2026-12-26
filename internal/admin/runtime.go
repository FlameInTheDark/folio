package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/firebase/genkit/go/genkit"
	genkitollama "github.com/firebase/genkit/go/plugins/ollama"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/bwmarrin/snowflake"

	"github.com/FlameInTheDark/folio/internal/cache"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/llm/ollama"
	"github.com/FlameInTheDark/folio/internal/llm/openaicompat"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/FlameInTheDark/folio/internal/vector"
)

type RuntimeDeps struct {
	Pool                    *pgxpool.Pool
	Node                    *snowflake.Node
	Search                  *filesearch.Service
	SearchEngine            searchengine.Engine
	Storage                 storage.Storage
	Vectors                 vector.Storage
	Calendar                *calendarservice.Service
	IngestQueue             queue.Queue
	SearchQueue             queue.Queue
	Notifications           *notifications.Service
	ChatConfig              chatservice.Config
	ChatPluginTimeout       int
	EmbeddingTimeout        time.Duration
	MaxEmbeddingConcurrent  int
	InitialVectorDimensions int
}

type Runtime struct {
	mu       sync.RWMutex
	svc      *Service
	deps     RuntimeDeps
	genkit   *genkit.Genkit
	search   *filesearch.Service
	chat     *chatservice.Service
	ingester *ingest.Ingester

	provider                   admindb.AiProvider
	embeddingProviderID        int64
	embeddingBaseURL           string
	embeddingProviderUpdatedAt time.Time
	providerHealthy            bool
	providerError              string
	embedder                   llm.Embedding
	describer                  llm.Describer
	embeddingAvailable         bool
	embeddingError             string
	embeddingModel             string
	embeddingDims              int
	vectorDims                 int
	chatAvailable              bool
	chatTools                  bool
	chatVision                 bool
	chatAudio                  bool
	chatReason                 string
	chatModel                  string
	enabled                    bool
	processMedia               bool
	pendingIndexReset          bool
	lastApplyAt                time.Time
}

type Counts struct {
	Total      int64 `json:"total"`
	Pending    int64 `json:"pending"`
	Processing int64 `json:"processing"`
	Indexed    int64 `json:"indexed"`
	Failed     int64 `json:"failed"`
	Skipped    int64 `json:"skipped"`
}

type AIStatus struct {
	Enabled             bool         `json:"enabled"`
	Provider            ProviderView `json:"provider"`
	ProviderHealthy     bool         `json:"provider_healthy"`
	ProviderError       string       `json:"provider_error,omitempty"`
	EmbeddingAvailable  bool         `json:"embedding_available"`
	EmbeddingModel      string       `json:"embedding_model"`
	EmbeddingDimensions int          `json:"embedding_dimensions"`
	EmbeddingError      string       `json:"embedding_error,omitempty"`
	ChatAvailable       bool         `json:"chat_available"`
	ChatModel           string       `json:"chat_model"`
	ChatToolsEnabled    bool         `json:"chat_tools_enabled"`
	ChatVisionEnabled   bool         `json:"chat_vision_enabled"`
	ChatAudioEnabled    bool         `json:"chat_audio_enabled"`
	ChatReason          string       `json:"chat_reason,omitempty"`
	ProcessMedia        bool         `json:"process_media"`
	Counts              Counts       `json:"counts"`
	LastAppliedAt       *time.Time   `json:"last_applied_at,omitempty" swaggertype:"string" format:"date-time"`
}

type recretableVectorStore interface {
	Recreate(ctx context.Context, dimensions int) error
}

type chatModelRegistrar interface {
	RegisterChatModel(ctx context.Context, g *genkit.Genkit, modelName string, info llm.ChatModelInfo) error
}

func NewRuntime(ctx context.Context, svc *Service, deps RuntimeDeps) (*Runtime, error) {
	if svc == nil {
		return nil, errors.New("admin service is required")
	}
	if deps.EmbeddingTimeout <= 0 {
		deps.EmbeddingTimeout = 3 * time.Minute
	}
	if deps.MaxEmbeddingConcurrent <= 0 {
		deps.MaxEmbeddingConcurrent = 1
	}
	r := &Runtime{
		svc:        svc,
		deps:       deps,
		search:     deps.Search,
		vectorDims: deps.InitialVectorDimensions,
	}
	settings, err := svc.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := svc.ActiveProvider(ctx, settings)
	if err != nil {
		slog.Warn("unable to resolve active AI provider", slog.String("error", err.Error()))
	}
	r.provider = provider
	serverAddress := svc.cfg.OllamaHost
	if strings.EqualFold(provider.Kind, llm.KindOllama) && strings.TrimSpace(provider.BaseUrl) != "" {
		serverAddress = provider.BaseUrl
	}
	if strings.TrimSpace(serverAddress) == "" {
		serverAddress = "http://localhost:11434"
	}
	timeoutSeconds := deps.ChatPluginTimeout
	if timeoutSeconds <= 0 {
		timeoutSeconds = 300
	}
	r.genkit = genkit.Init(ctx, genkit.WithPlugins(&genkitollama.Ollama{
		ServerAddress: serverAddress,
		Timeout:       timeoutSeconds,
	}))
	chatCfg := deps.ChatConfig
	chatCfg.Model = "ollama/" + strings.TrimPrefix(strings.TrimSpace(settings.AI.ChatModel), "ollama/")
	calendarOn := func(ctx context.Context) bool {
		loaded, err := svc.GetSettings(ctx)
		return err == nil && loaded.Calendar.Enabled
	}
	r.chat = chatservice.New(deps.Pool, deps.Search, deps.SearchEngine, deps.Storage, deps.Calendar, calendarOn, r.genkit, deps.Node, chatCfg)
	r.ingester = ingest.New(deps.Pool, deps.Storage, nil, deps.Vectors, deps.IngestQueue, deps.Node, settings.AI.EmbeddingModel)
	r.ingester.SetNotifier(deps.Notifications)
	if err := r.applyLocked(ctx, settings, settings, 0, true); err != nil {
		slog.Warn("unable to apply initial AI settings", slog.String("error", err.Error()))
	}
	return r, nil
}

func (r *Runtime) Search() *filesearch.Service { return r.search }
func (r *Runtime) Chat() *chatservice.Service  { return r.chat }
func (r *Runtime) Ingester() *ingest.Ingester  { return r.ingester }
func (r *Runtime) Enabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

func (r *Runtime) providerAdapter(row admindb.AiProvider) (llm.Provider, error) {
	kind := strings.ToLower(strings.TrimSpace(row.Kind))
	cfg := llm.ProviderConfig{
		ID:      row.ID,
		Kind:    kind,
		Name:    row.Name,
		BaseURL: row.BaseUrl,
		APIKey:  r.svc.ProviderSecret(row),
	}
	switch kind {
	case llm.KindOllama:
		return ollama.NewProvider(context.Background(), cfg, 30*time.Second)
	case llm.KindOpenRouter, llm.KindOpenAICompatible:
		return openaicompat.NewProvider(context.Background(), cfg, 30*time.Second)
	default:
		return nil, fmt.Errorf("%w: provider kind %q is not supported", ErrInvalidProvider, row.Kind)
	}
}

func modelNameForProvider(adapter llm.Provider, modelName string) string {
	modelName = strings.TrimSpace(modelName)
	if adapter != nil && adapter.Kind() == llm.KindOllama {
		return strings.TrimPrefix(modelName, "ollama/")
	}
	return modelName
}

func (r *Runtime) Apply(ctx context.Context, actorID int64, previous, next Settings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(ctx, previous, next, actorID, false)
}

func (r *Runtime) applyLocked(ctx context.Context, previous, next Settings, actorID int64, initial bool) error {
	r.enabled = next.AI.Enabled
	r.processMedia = next.AI.ProcessMedia

	oldProvider := r.provider
	oldEmbeddingProviderID := r.embeddingProviderID
	oldEmbeddingBaseURL := r.embeddingBaseURL

	chatProviderRow, chatProviderErr := r.svc.ActiveProvider(ctx, next)
	var chatAdapter llm.Provider
	if chatProviderErr == nil {
		chatAdapter, chatProviderErr = r.providerAdapter(chatProviderRow)
	}
	if chatProviderErr != nil {
		r.providerError = chatProviderErr.Error()
		r.providerHealthy = false
		r.chatAvailable = false
		r.chatReason = "AI provider is not configured"
		r.describer = nil
		r.chat.SetModelState("", false, false, false, false, r.chatReason)
	} else {
		r.provider = chatProviderRow
		chatProviderChanged := initial ||
			oldProvider.ID != chatProviderRow.ID ||
			oldProvider.BaseUrl != chatProviderRow.BaseUrl ||
			!oldProvider.UpdatedAt.Time.Equal(chatProviderRow.UpdatedAt.Time)
		if chatProviderChanged && !initial && strings.EqualFold(chatProviderRow.Kind, llm.KindOllama) &&
			oldProvider.BaseUrl != "" && !strings.EqualFold(oldProvider.BaseUrl, chatProviderRow.BaseUrl) {
			slog.Warn("Ollama provider base URL changed; restart the backend for Genkit chat to use the new address",
				slog.String("base_url", chatProviderRow.BaseUrl))
		}
		chatChanged := chatProviderChanged || initial ||
			previous.AI.ChatModel != next.AI.ChatModel ||
			previous.AI.ProviderID != next.AI.ProviderID ||
			previous.AI.Enabled != next.AI.Enabled ||
			r.chat.Model() == ""
		chatModelInput := modelNameForProvider(chatAdapter, next.AI.ChatModel)
		chatModelRef := chatAdapter.ChatModelRef(next.AI.ChatModel)
		if chatChanged {
			info, inspectErr := chatAdapter.InspectChatModel(ctx, chatModelInput)
			available := next.AI.Enabled && info.Available && inspectErr == nil
			reason := info.Reason
			if inspectErr != nil && reason == "" {
				reason = "unable to connect to provider"
			}
			if !next.AI.Enabled {
				reason = "AI is disabled by administrator"
			}
			if available {
				if registrar, ok := chatAdapter.(chatModelRegistrar); ok {
					if registerErr := registrar.RegisterChatModel(ctx, r.genkit, next.AI.ChatModel, info); registerErr != nil {
						inspectErr = registerErr
						available = false
						reason = registerErr.Error()
					}
				}
			}
			if inspectErr != nil {
				r.providerHealthy = false
				r.providerError = inspectErr.Error()
			} else {
				r.providerHealthy = true
				r.providerError = ""
			}
			r.chatAvailable = available
			r.chatTools = available && info.ToolsEnabled
			r.chatVision = available && info.VisionEnabled
			r.chatAudio = available && info.AudioEnabled
			r.chatReason = reason
			r.chatModel = chatModelRef
			r.chat.SetModelState(chatModelRef, available, r.chatTools, r.chatVision, r.chatAudio, reason)
			if available {
				if describer, descErr := chatAdapter.NewDescriber(ctx, chatModelInput, 1, 5*time.Minute); descErr == nil {
					r.describer = describer
				} else {
					r.describer = nil
					slog.Warn("description model unavailable", slog.String("model", next.AI.ChatModel), slog.String("error", descErr.Error()))
				}
			} else {
				r.describer = nil
			}
		} else if next.AI.Enabled {
			r.providerHealthy = r.embeddingAvailable || r.chatAvailable
		}
	}

	embeddingProviderRow, embeddingProviderErr := r.svc.ActiveEmbeddingProvider(ctx, next)
	var embeddingAdapter llm.Provider
	if embeddingProviderErr == nil {
		embeddingAdapter, embeddingProviderErr = r.providerAdapter(embeddingProviderRow)
	}
	embeddingConfigChanged := !initial && (previous.AI.EmbeddingProviderID != next.AI.EmbeddingProviderID ||
		previous.AI.EmbeddingModel != next.AI.EmbeddingModel ||
		previous.AI.EmbeddingDimensions != next.AI.EmbeddingDimensions)
	if initial && next.AI.EmbeddingDimensions != r.vectorDims {
		embeddingConfigChanged = true
	}
	if embeddingProviderErr != nil {
		r.embedder = nil
		r.embeddingAvailable = false
		r.embeddingError = embeddingProviderErr.Error()
		r.embeddingModel = next.AI.EmbeddingModel
		r.embeddingDims = next.AI.EmbeddingDimensions
		r.embeddingProviderID = 0
		r.embeddingBaseURL = ""
		r.embeddingProviderUpdatedAt = time.Time{}
		slog.Warn("embedding provider unavailable", slog.String("error", embeddingProviderErr.Error()))
	} else {
		embeddingProviderChanged := initial || r.embedder == nil ||
			oldEmbeddingProviderID != embeddingProviderRow.ID ||
			oldEmbeddingBaseURL != embeddingProviderRow.BaseUrl ||
			!r.embeddingProviderUpdatedAt.Equal(embeddingProviderRow.UpdatedAt.Time)
		embeddingChanged := embeddingProviderChanged ||
			previous.AI.EmbeddingProviderID != next.AI.EmbeddingProviderID ||
			previous.AI.EmbeddingModel != next.AI.EmbeddingModel ||
			previous.AI.EmbeddingDimensions != next.AI.EmbeddingDimensions
		if !initial && (oldEmbeddingProviderID != embeddingProviderRow.ID || oldEmbeddingBaseURL != embeddingProviderRow.BaseUrl) {
			embeddingConfigChanged = true
		}
		if embeddingChanged {
			embedder, embedErr := embeddingAdapter.NewEmbedding(ctx, modelNameForProvider(embeddingAdapter, next.AI.EmbeddingModel), next.AI.EmbeddingDimensions,
				r.deps.MaxEmbeddingConcurrent, r.deps.EmbeddingTimeout)
			if embedErr != nil {
				r.embedder = nil
				r.embeddingAvailable = false
				r.embeddingError = embedErr.Error()
				slog.Warn("embedding model unavailable", slog.String("model", next.AI.EmbeddingModel), slog.String("error", embedErr.Error()))
			} else {
				r.embedder = embedder
				r.embeddingAvailable = true
				r.embeddingError = ""
			}
			r.embeddingProviderID = embeddingProviderRow.ID
			r.embeddingBaseURL = embeddingProviderRow.BaseUrl
			r.embeddingProviderUpdatedAt = embeddingProviderRow.UpdatedAt.Time
		}
		r.embeddingModel = next.AI.EmbeddingModel
		r.embeddingDims = next.AI.EmbeddingDimensions
	}

	if r.search != nil {
		r.search.SetProcessMedia(next.AI.ProcessMedia)
		r.search.SetEmbedding(r.embedder)
		r.search.SetEmbeddingConfig(next.AI.EmbeddingModel, next.AI.EmbeddingDimensions)
		r.search.SetEnabled(next.AI.Enabled)
		r.search.SetThresholds(next.AI.RetrievalMinScore, next.AI.RetrievalScoreRatio)
	}
	if r.ingester != nil {
		enableIngest := next.AI.Enabled && r.embedder != nil
		r.ingester.UpdateRuntime(r.embedder, next.AI.EmbeddingModel, next.AI.EmbeddingDimensions, enableIngest, next.AI.ProcessMedia, r.describer, next.AI.ChatModel, r.chatVision, r.chatAudio)
	}
	r.lastApplyAt = time.Now()

	if embeddingConfigChanged {
		if !next.AI.Enabled || r.embedder == nil {
			r.pendingIndexReset = true
		}
	}
	if next.AI.Enabled && r.embedder != nil && (embeddingConfigChanged || r.pendingIndexReset) {
		r.pendingIndexReset = false
		if _, err := r.reindexAllLocked(ctx, actorID, "embedding_model_changed", true); err != nil {
			r.pendingIndexReset = true
			slog.Warn("unable to reindex after embedding model change", slog.String("error", err.Error()))
		}
	}
	return nil
}

func (r *Runtime) ReloadProvider(ctx context.Context, providerID int64) error {
	settings, err := r.svc.GetSettings(ctx)
	if err != nil {
		return err
	}
	if settings.AI.ProviderID != providerID {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(ctx, settings, settings, 0, false)
}

func (r *Runtime) ListModels(ctx context.Context, providerID int64) ([]llm.Model, error) {
	row, err := r.svc.GetProviderRow(ctx, providerID)
	if err != nil {
		return nil, err
	}
	adapter, err := r.providerAdapter(row)
	if err != nil {
		return nil, err
	}
	cacheStore := r.svc.cacheStore
	if cacheStore == nil {
		return adapter.ListModels(ctx)
	}
	key := fmt.Sprintf("admin:models:%d:%d", row.ID, row.UpdatedAt.Time.UTC().UnixNano())
	return cache.GetOrLoad(ctx, cacheStore, key, 10*time.Minute, func(ctx context.Context) ([]llm.Model, error) {
		return adapter.ListModels(ctx)
	})
}

func (r *Runtime) TestProvider(ctx context.Context, providerID int64) error {
	row, err := r.svc.GetProviderRow(ctx, providerID)
	if err != nil {
		return err
	}
	adapter, err := r.providerAdapter(row)
	if err != nil {
		return err
	}
	return adapter.Test(ctx)
}

func (s *Service) ReindexAll(ctx context.Context, actorID int64, reason string) (int, error) {
	runtime := s.Runtime()
	if runtime == nil {
		return 0, errors.New("AI runtime is not available")
	}
	return runtime.ReindexAll(ctx, actorID, reason)
}

func (r *Runtime) ReindexAll(ctx context.Context, actorID int64, reason string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return 0, errors.New("AI indexing is disabled")
	}
	// A full reindex clears the old vector collection and chunk rows first,
	// otherwise stale points from old extraction/embedding logic can survive
	// and break search or return outdated metadata.
	return r.reindexAllLocked(ctx, actorID, reason, true)
}

func (r *Runtime) reindexAllLocked(ctx context.Context, actorID int64, reason string, resetIndex bool) (int, error) {
	if r.deps.Vectors == nil {
		return 0, errors.New("vector storage is unavailable")
	}
	if resetIndex {
		if recretable, ok := r.deps.Vectors.(recretableVectorStore); ok {
			if err := recretable.Recreate(ctx, r.embeddingDims); err != nil {
				return 0, err
			}
			r.vectorDims = r.embeddingDims
		}
		if err := r.svc.q.ClearFileChunks(ctx); err != nil {
			return 0, err
		}
	}
	var ingestEvents, indexEvents []int64
	err := pgx.BeginFunc(ctx, r.svc.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		if err := q.MarkAllFilesIndexPending(ctx); err != nil {
			return err
		}
		var err error
		ingestEvents, err = q.UpsertAllFileIngestEvents(ctx)
		if err != nil {
			return err
		}
		indexEvents, err = q.UpsertAllFileIndexEvents(ctx)
		if err != nil {
			return err
		}
		if actorID > 0 {
			meta := map[string]any{"reason": reason, "files": len(ingestEvents)}
			if err := r.svc.auditWith(ctx, q, actorID, "ai.reindexed", "ai", "workspace", meta); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if r.deps.IngestQueue != nil {
		for _, id := range ingestEvents {
			if err := r.deps.IngestQueue.Enqueue(ctx, fmt.Sprintf("%d", id)); err != nil {
				slog.Warn("unable to enqueue ingest event", slog.Int64("event_id", id), slog.String("error", err.Error()))
			}
		}
	}
	if r.deps.SearchQueue != nil {
		for _, id := range indexEvents {
			if err := r.deps.SearchQueue.Enqueue(ctx, fmt.Sprintf("%d", id)); err != nil {
				slog.Warn("unable to enqueue search event", slog.Int64("event_id", id), slog.String("error", err.Error()))
			}
		}
	}
	slog.Info("workspace reindex queued", slog.String("reason", reason), slog.Int("files", len(ingestEvents)))
	return len(ingestEvents), nil
}

func (r *Runtime) Status(ctx context.Context) (AIStatus, error) {
	r.mu.RLock()
	status := AIStatus{
		Enabled:             r.enabled,
		Provider:            providerView(r.provider),
		ProviderHealthy:     r.providerHealthy,
		ProviderError:       r.providerError,
		EmbeddingAvailable:  r.embeddingAvailable,
		EmbeddingModel:      r.embeddingModel,
		EmbeddingDimensions: r.embeddingDims,
		EmbeddingError:      r.embeddingError,
		ChatAvailable:       r.chatAvailable,
		ChatModel:           r.chatModel,
		ChatToolsEnabled:    r.chatTools,
		ChatVisionEnabled:   r.chatVision,
		ChatAudioEnabled:    r.chatAudio,
		ChatReason:          r.chatReason,
		ProcessMedia:        r.processMedia,
	}
	if !r.lastApplyAt.IsZero() {
		t := r.lastApplyAt
		status.LastAppliedAt = &t
	}
	r.mu.RUnlock()

	loadCounts := func(ctx context.Context) (admindb.CountFileIndexStatusesRow, error) {
		return r.svc.q.CountFileIndexStatuses(ctx)
	}
	var counts admindb.CountFileIndexStatusesRow
	var err error
	if r.svc.cacheStore != nil {
		counts, err = cache.GetOrLoad(ctx, r.svc.cacheStore, "admin:ai:index-counts", 4*time.Second, loadCounts)
	} else {
		counts, err = loadCounts(ctx)
	}
	if err != nil {
		return status, err
	}
	status.Counts = Counts{
		Total: counts.Total, Pending: counts.Pending, Processing: counts.Processing,
		Indexed: counts.Indexed, Failed: counts.Failed, Skipped: counts.Skipped,
	}
	return status, nil
}

func (r *Runtime) ProviderAdapterForTest(ctx context.Context, providerID int64) (llm.Provider, error) {
	row, err := r.svc.GetProviderRow(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return r.providerAdapter(row)
}
