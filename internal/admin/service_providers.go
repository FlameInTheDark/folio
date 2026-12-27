package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/jackc/pgx/v5"
)

func providerView(p admindb.AiProvider) ProviderView {
	return ProviderView{
		ID: p.ID, Kind: p.Kind, Name: p.Name, BaseURL: p.BaseUrl, Enabled: p.Enabled,
		HasAPIKey: p.ApiKeyCiphertext != nil && *p.ApiKeyCiphertext != "", APIKeyLast4: p.ApiKeyLast4,
		CreatedAt: p.CreatedAt.Time, UpdatedAt: p.UpdatedAt.Time,
	}
}

func (s *Service) ListProviders(ctx context.Context) ([]ProviderView, error) {
	rows, err := s.q.ListAIProviders(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]ProviderView, 0, len(rows))
	for _, row := range rows {
		items = append(items, providerView(row))
	}
	return items, nil
}

func validateProviderInput(kind, name, baseURL string) (string, string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = "ollama"
	}
	if kind == "openai" {
		kind = "openai-compatible"
	}
	switch kind {
	case "ollama", "openrouter", "openai-compatible":
	default:
		return "", "", "", fmt.Errorf("%w: provider kind %q is not supported", ErrInvalidInput, kind)
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return "", "", "", fmt.Errorf("%w: provider name is required and must be at most 80 characters", ErrInvalidInput)
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" && kind == "openrouter" {
		baseURL = "https://openrouter.ai/api/v1"
	}
	if baseURL == "" {
		return "", "", "", fmt.Errorf("%w: provider base URL is required", ErrInvalidInput)
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", "", fmt.Errorf("%w: provider base URL must be a valid http(s) URL", ErrInvalidInput)
	}
	return kind, name, baseURL, nil
}

func (s *Service) CreateProvider(ctx context.Context, actorID int64, input ProviderInput) (ProviderView, error) {
	kind, name, baseURL, err := validateProviderInput(input.Kind, input.Name, input.BaseURL)
	if err != nil {
		return ProviderView{}, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	var ciphertext *string
	last4 := ""
	if input.APIKey != nil && strings.TrimSpace(*input.APIKey) != "" {
		key := strings.TrimSpace(*input.APIKey)
		enc, err := s.encryptSecret(key)
		if err != nil {
			return ProviderView{}, err
		}
		ciphertext = &enc
		if len(key) > 4 {
			last4 = key[len(key)-4:]
		} else {
			last4 = key
		}
	}
	if kind == "openrouter" && ciphertext == nil {
		return ProviderView{}, fmt.Errorf("%w: API key is required for OpenRouter", ErrInvalidInput)
	}
	var row admindb.AiProvider
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		created, err := q.CreateAIProvider(ctx, admindb.CreateAIProviderParams{
			ID: s.node.Generate().Int64(), Kind: kind, Name: name, BaseUrl: baseURL,
			ApiKeyCiphertext: ciphertext, ApiKeyLast4: last4, Enabled: enabled, Options: json.RawMessage(`{}`),
		})
		if err != nil {
			return err
		}
		row = created
		return s.auditWith(ctx, q, actorID, "ai_provider.created", "ai_provider", fmt.Sprintf("%d", created.ID), map[string]any{
			"kind": kind, "name": name, "base_url": baseURL,
		})
	})
	if err != nil {
		return ProviderView{}, err
	}
	return providerView(row), nil
}

func (s *Service) UpdateProvider(ctx context.Context, actorID, id int64, input ProviderInput) (ProviderView, error) {
	kind, name, baseURL, err := validateProviderInput(input.Kind, input.Name, input.BaseURL)
	if err != nil {
		return ProviderView{}, err
	}
	existing, err := s.q.GetAIProvider(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProviderView{}, ErrNotFound
		}
		return ProviderView{}, err
	}
	if existing.Kind != kind {
		return ProviderView{}, fmt.Errorf("%w: provider kind cannot be changed", ErrInvalidProvider)
	}
	if kind == "openrouter" && (existing.ApiKeyCiphertext == nil || *existing.ApiKeyCiphertext == "") && (input.APIKey == nil || strings.TrimSpace(*input.APIKey) == "") {
		return ProviderView{}, fmt.Errorf("%w: API key is required for OpenRouter", ErrInvalidInput)
	}
	enabled := existing.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	var ciphertext *string
	var last4 *string
	if input.APIKey != nil {
		key := strings.TrimSpace(*input.APIKey)
		if key != "" {
			enc, err := s.encryptSecret(key)
			if err != nil {
				return ProviderView{}, err
			}
			ciphertext = &enc
			tail := key
			if len(key) > 4 {
				tail = key[len(key)-4:]
			}
			last4 = &tail
		}
	}
	var row admindb.AiProvider
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		updated, err := q.UpdateAIProvider(ctx, admindb.UpdateAIProviderParams{
			Name: name, BaseUrl: baseURL, Enabled: enabled, Options: json.RawMessage(`{}`),
			ApiKeyCiphertext: ciphertext, ApiKeyLast4: last4, ID: id,
		})
		if err != nil {
			return err
		}
		row = updated
		return s.auditWith(ctx, q, actorID, "ai_provider.updated", "ai_provider", fmt.Sprintf("%d", id), map[string]any{
			"name": name, "base_url": baseURL, "enabled": enabled,
		})
	})
	if err != nil {
		return ProviderView{}, err
	}
	if runtime := s.Runtime(); runtime != nil {
		_ = runtime.ReloadProvider(ctx, id)
	}
	return providerView(row), nil
}

func (s *Service) DeleteProvider(ctx context.Context, actorID, id int64) error {
	settings, _ := s.GetSettings(ctx)
	if settings.AI.ProviderID == id || settings.AI.EmbeddingProviderID == id {
		return fmt.Errorf("cannot delete a provider selected in AI settings")
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		provider, err := q.GetAIProvider(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		n, err := q.DeleteAIProvider(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.auditWith(ctx, q, actorID, "ai_provider.deleted", "ai_provider", fmt.Sprintf("%d", id), map[string]any{
			"name": provider.Name,
		})
	})
}

func (s *Service) GetProviderRow(ctx context.Context, id int64) (admindb.AiProvider, error) {
	row, err := s.q.GetAIProvider(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return admindb.AiProvider{}, ErrNotFound
		}
		return admindb.AiProvider{}, err
	}
	return row, nil
}

func (s *Service) ProviderSecret(row admindb.AiProvider) string {
	if row.ApiKeyCiphertext == nil || *row.ApiKeyCiphertext == "" {
		return ""
	}
	plain, err := s.decryptSecret(*row.ApiKeyCiphertext)
	if err != nil {
		slog.Warn("unable to decrypt provider API key", slog.Int64("provider_id", row.ID), slog.String("error", err.Error()))
		return ""
	}
	return plain
}

func (s *Service) ActiveProvider(ctx context.Context, settings Settings) (admindb.AiProvider, error) {
	if settings.AI.ProviderID > 0 {
		row, err := s.q.GetAIProvider(ctx, settings.AI.ProviderID)
		if err == nil {
			return row, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return admindb.AiProvider{}, err
		}
	}
	rows, err := s.q.ListAIProviders(ctx)
	if err != nil {
		return admindb.AiProvider{}, err
	}
	for _, row := range rows {
		if row.Enabled {
			return row, nil
		}
	}
	if len(rows) > 0 {
		return rows[0], nil
	}
	return admindb.AiProvider{}, ErrInvalidProvider
}

func (s *Service) ActiveEmbeddingProvider(ctx context.Context, settings Settings) (admindb.AiProvider, error) {
	if settings.AI.EmbeddingProviderID > 0 {
		row, err := s.q.GetAIProvider(ctx, settings.AI.EmbeddingProviderID)
		if err == nil {
			return row, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return admindb.AiProvider{}, err
		}
	}
	return s.ActiveProvider(ctx, settings)
}
