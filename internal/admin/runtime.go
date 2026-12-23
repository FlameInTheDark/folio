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

	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/llm/ollama"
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
	IngestQueue             queue.Queue
	SearchQueue             queue.Queue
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

	provider           admindb.AiProvider
	providerHealthy    bool
	providerError      string
	embedder           llm.Embedding
	describer          llm.Describer
	embeddingAvailable bool
	embeddingError     string
	embeddingModel     string
	embeddingDims      int
	vectorDims         int
	chatAvailable      bool
	chatTools          bool
	chatVision         bool
	chatAudio          bool
	chatReason         string
	chatModel          string
	enabled            bool
	processMedia       bool
	pendingIndexReset  bool
	lastApplyAt        time.Time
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
	serverAddress := provider.BaseUrl
	if strings.TrimSpace(serverAddress) == "" {
		serverAddress = svc.cfg.OllamaHost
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
	r.chat = chatservice.New(deps.Pool, deps.Search, deps.SearchEngine, deps.Storage, r.genkit, deps.Node, chatCfg)
	r.ingester = ingest.New(deps.Pool, deps.Storage, nil, deps.Vectors, deps.IngestQueue, deps.Node, settings.AI.EmbeddingModel)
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
	if strings.TrimSpace(row.Kind) != "ollama" {
		return nil, fmt.Errorf("%w: provider kind %q is not supported yet", ErrInvalidProvider, row.Kind)
	}
	cfg := llm.ProviderConfig{
		Kind:    row.Kind,
		Name:    row.Name,
		BaseURL: row.BaseUrl,
		APIKey:  r.svc.ProviderSecret(row),
	}
	return ollama.NewProvider(context.Background(), cfg, 30*time.Second)
}

func (r *Runtime) Apply(ctx context.Context, actorID int64, previous, next Settings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyLocked(ctx, previous, next, actorID, false)
}

func (r *Runtime) applyLocked(ctx context.Context, previous, next Settings, actorID int64, initial bool) error {
	providerRow, err := r.svc.ActiveProvider(ctx, next)
	if err != nil {
		r.enabled = next.AI.Enabled
		r.providerError = err.Error()
		r.providerHealthy = false
		r.embeddingAvailable = false
		r.embeddingError = "AI provider is not configured"
		r.embedder = nil
		r.describer = nil
		r.chatAvailable = false
		r.chatReason = "AI provider is not configured"
		if r.search != nil {
			r.search.SetEnabled(false)
			r.search.SetEmbedding(nil)
		}
		if r.ingester != nil {
			r.ingester.UpdateRuntime(nil, next.AI.EmbeddingModel, false, next.AI.ProcessMedia, nil, next.AI.ChatModel, false, false)
		}
		r.chat.SetModelState("", false, false, false, false, r.chatReason)
		r.lastApplyAt = time.Now()
		return err
	}
	oldBaseURL := r.provider.BaseUrl
	r.provider = providerRow
	adapter, err := r.providerAdapter(providerRow)
	if err != nil {
		r.providerError = err.Error()
		r.providerHealthy = false
		r.embedder = nil
		r.describer = nil
		r.embeddingAvailable = false
		r.embeddingError = err.Error()
		r.chatAvailable = false
		r.chatReason = err.Error()
		r.enabled = next.AI.Enabled
		r.processMedia = next.AI.ProcessMedia
		if r.search != nil {
			r.search.SetEnabled(false)
			r.search.SetEmbedding(nil)
		}
		if r.ingester != nil {
			r.ingester.UpdateRuntime(nil, next.AI.EmbeddingModel, false, next.AI.ProcessMedia, nil, next.AI.ChatModel, false, false)
		}
		r.chat.SetModelState("", false, false, false, false, r.chatReason)
		r.lastApplyAt = time.Now()
		return err
	}

	wasProvider := previous.AI.ProviderID
	if previous.AI.ProviderID == 0 && !initial {
		wasProvider = providerRow.ID
	}
	hostChanged := !initial && oldBaseURL != "" && !strings.EqualFold(oldBaseURL, providerRow.BaseUrl)
	if hostChanged {
		slog.Warn("AI provider base URL changed; restart the backend for Genkit chat to use the new address",
			slog.String("base_url", providerRow.BaseUrl))
	}

	embeddingChanged := initial || hostChanged ||
		wasProvider != providerRow.ID ||
		previous.AI.EmbeddingModel != next.AI.EmbeddingModel ||
		previous.AI.EmbeddingDimensions != next.AI.EmbeddingDimensions ||
		r.embedder == nil
	embeddingErr := ""
	if embeddingChanged {
		embedder, err := adapter.NewEmbedding(ctx, next.AI.EmbeddingModel, next.AI.EmbeddingDimensions,
			r.deps.MaxEmbeddingConcurrent, r.deps.EmbeddingTimeout)
		if err != nil {
			embeddingErr = err.Error()
			r.embedder = nil
			r.embeddingAvailable = false
			r.embeddingError = err.Error()
			slog.Warn("embedding model unavailable", slog.String("model", next.AI.EmbeddingModel), slog.String("error", err.Error()))
		} else {
			r.embedder = embedder
			r.embeddingAvailable = true
			r.embeddingError = ""
		}
		r.embeddingModel = next.AI.EmbeddingModel
		r.embeddingDims = next.AI.EmbeddingDimensions
	} else {
		r.embeddingModel = next.AI.EmbeddingModel
		r.embeddingDims = next.AI.EmbeddingDimensions
	}

	embeddingConfigChanged := !initial && (hostChanged || wasProvider != providerRow.ID ||
		previous.AI.EmbeddingModel != next.AI.EmbeddingModel ||
		previous.AI.EmbeddingDimensions != next.AI.EmbeddingDimensions)
	if initial && next.AI.EmbeddingDimensions != r.vectorDims {
		embeddingConfigChanged = true
	}

	chatChanged := embeddingChanged || initial ||
		previous.AI.ChatModel != next.AI.ChatModel ||
		previous.AI.ProviderID != next.AI.ProviderID ||
		previous.AI.Enabled != next.AI.Enabled ||
		r.chat.Model() == ""
	chatModelRef := adapter.ChatModelRef(next.AI.ChatModel)
	if chatChanged {
		info, inspectErr := adapter.InspectChatModel(ctx, strings.TrimPrefix(strings.TrimSpace(next.AI.ChatModel), "ollama/"))
		available := next.AI.Enabled && info.Available && inspectErr == nil
		reason := info.Reason
		if inspectErr != nil && reason == "" {
			reason = "unable to connect to Ollama"
		}
		if !next.AI.Enabled {
			reason = "AI is disabled by administrator"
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
			if describer, descErr := adapter.NewDescriber(ctx, strings.TrimPrefix(strings.TrimSpace(next.AI.ChatModel), "ollama/"), 1, 5*time.Minute); descErr == nil {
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

	r.enabled = next.AI.Enabled
	r.processMedia = next.AI.ProcessMedia
	if r.search != nil {
		r.search.SetEmbedding(r.embedder)
		r.search.SetEnabled(next.AI.Enabled)
		r.search.SetThresholds(next.AI.RetrievalMinScore, next.AI.RetrievalScoreRatio)
	}
	if r.ingester != nil {
		enableIngest := next.AI.Enabled && r.embedder != nil
		r.ingester.UpdateRuntime(r.embedder, next.AI.EmbeddingModel, enableIngest, next.AI.ProcessMedia, r.describer, next.AI.ChatModel, r.chatVision, r.chatAudio)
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
	if embeddingErr != "" {
		_ = embeddingErr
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
	return adapter.ListModels(ctx)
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
	return r.reindexAllLocked(ctx, actorID, reason, false)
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

	counts, err := r.svc.q.CountFileIndexStatuses(ctx)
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
