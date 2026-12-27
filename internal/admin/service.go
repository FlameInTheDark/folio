package admin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrVersionConflict = errors.New("settings were updated by another administrator; reload and try again")
	ErrInvitationGone  = errors.New("invitation is no longer pending")
	ErrEmailExists     = errors.New("a member with this email already exists")
	ErrLastAdmin       = errors.New("cannot remove the last active system administrator")
	ErrPendingInvite   = errors.New("a pending invitation already exists for this email")
	ErrNotFound        = errors.New("not found")
	ErrInvalidInvite   = errors.New("invitation is invalid, expired, or was already used")
	ErrInvalidProvider = errors.New("invalid AI provider")
	ErrInvalidSettings = errors.New("invalid settings")
	ErrInvalidInput    = errors.New("invalid input")
)

type Config struct {
	PublicURL           string
	EncryptionKey       string
	Defaults            Defaults
	OllamaHost          string
	OllamaTimeout       time.Duration
	OllamaMaxConcurrent int
	SMTP                SMTPConfig
}

type Service struct {
	pool       *pgxpool.Pool
	q          *admindb.Queries
	node       *snowflake.Node
	cfg        Config
	mailer     *Mailer
	cacheStore *cache.Cache

	settingsMu      sync.RWMutex
	settings        Settings
	settingsVersion int32
	settingsLoaded  bool
	updateMu        sync.Mutex

	runtimeMu sync.RWMutex
	runtime   *Runtime
}

func NewService(pool *pgxpool.Pool, node *snowflake.Node, cfg Config) *Service {
	if strings.TrimSpace(cfg.PublicURL) == "" {
		cfg.PublicURL = "http://localhost:3000"
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if cfg.OllamaTimeout <= 0 {
		cfg.OllamaTimeout = 3 * time.Minute
	}
	if cfg.OllamaMaxConcurrent <= 0 {
		cfg.OllamaMaxConcurrent = 1
	}
	return &Service{
		pool:   pool,
		q:      admindb.New(pool),
		node:   node,
		cfg:    cfg,
		mailer: NewMailer(cfg.SMTP),
	}
}

func (s *Service) Pool() *pgxpool.Pool       { return s.pool }
func (s *Service) Node() *snowflake.Node     { return s.node }
func (s *Service) Config() Config            { return s.cfg }
func (s *Service) Queries() *admindb.Queries { return s.q }
func (s *Service) Mailer() *Mailer           { return s.mailer }
func (s *Service) PublicURL() string         { return s.cfg.PublicURL }

func (s *Service) SetCache(c *cache.Cache) {
	s.cacheStore = c
}

// InvalidateAuthCache forces authenticated requests to revalidate against
// Kratos and the local user record after security-sensitive admin actions.
func (s *Service) InvalidateAuthCache(ctx context.Context) {
	if s != nil && s.cacheStore != nil {
		s.cacheStore.Bump(ctx, cache.AuthGlobalVersionKey)
		s.cacheStore.Bump(ctx, cache.WebDAVCredsVersionKey)
	}
}

func (s *Service) Initialize(ctx context.Context) error {
	if err := s.ensureDefaultProvider(ctx); err != nil {
		return err
	}
	if _, err := s.GetSettings(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Service) ensureDefaultProvider(ctx context.Context) error {
	providers, err := s.q.ListAIProviders(ctx)
	if err != nil {
		return err
	}
	if len(providers) > 0 {
		return nil
	}
	host := strings.TrimSpace(s.cfg.OllamaHost)
	if host == "" {
		host = "http://localhost:11434"
	}
	_, err = s.q.CreateAIProvider(ctx, admindb.CreateAIProviderParams{
		ID:          s.node.Generate().Int64(),
		Kind:        "ollama",
		Name:        "Ollama",
		BaseUrl:     strings.TrimRight(host, "/"),
		ApiKeyLast4: "",
		Enabled:     true,
		Options:     json.RawMessage(`{}`),
	})
	if err != nil {
		return err
	}
	slog.Info("created default Ollama AI provider", slog.String("base_url", host))
	return nil
}

func (s *Service) loadSettingsFromDB(ctx context.Context) (Settings, int32, error) {
	row, err := s.q.GetInstanceSettings(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DefaultSettings(s.cfg.Defaults), 0, nil
		}
		return Settings{}, 0, err
	}
	settings := DefaultSettings(s.cfg.Defaults)
	if len(row.Settings) > 0 {
		if err := json.Unmarshal(row.Settings, &settings); err != nil {
			return Settings{}, 0, err
		}
	}
	return settings.Normalize(s.cfg.Defaults), row.Version, nil
}

func (s *Service) resolveProviderID(ctx context.Context, settings Settings) Settings {
	if settings.AI.ProviderID > 0 {
		return settings
	}
	providers, err := s.q.ListAIProviders(ctx)
	if err != nil || len(providers) == 0 {
		return settings
	}
	for _, provider := range providers {
		if provider.Enabled {
			settings.AI.ProviderID = provider.ID
			return settings
		}
	}
	settings.AI.ProviderID = providers[0].ID
	return settings
}

func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	settings, _, err := s.GetSettingsWithVersion(ctx)
	return settings, err
}

func (s *Service) GetSettingsWithVersion(ctx context.Context) (Settings, int32, error) {
	s.settingsMu.RLock()
	if s.settingsLoaded {
		settings, version := s.settings, s.settingsVersion
		s.settingsMu.RUnlock()
		return settings, version, nil
	}
	s.settingsMu.RUnlock()

	settings, version, err := s.loadSettingsFromDB(ctx)
	if err != nil {
		return Settings{}, 0, err
	}
	settings = s.resolveProviderID(ctx, settings)
	s.settingsMu.Lock()
	if !s.settingsLoaded {
		s.settings = settings
		s.settingsVersion = version
		s.settingsLoaded = true
	} else {
		settings, version = s.settings, s.settingsVersion
	}
	s.settingsMu.Unlock()
	return settings, version, nil
}

func (s *Service) SaveSettings(ctx context.Context, actorID int64, expectedVersion int32, next Settings) (Settings, int32, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	previous, currentVersion, err := s.GetSettingsWithVersion(ctx)
	if err != nil {
		return Settings{}, 0, err
	}
	if expectedVersion != currentVersion {
		return Settings{}, 0, ErrVersionConflict
	}
	next = next.NormalizeForSave().Normalize(s.cfg.Defaults)
	if err := next.Validate(); err != nil {
		return Settings{}, 0, fmt.Errorf("%w: %v", ErrInvalidSettings, err)
	}
	if next.AI.ProviderID > 0 {
		if _, err := s.q.GetAIProvider(ctx, next.AI.ProviderID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Settings{}, 0, fmt.Errorf("%w: provider not found", ErrInvalidProvider)
			}
			return Settings{}, 0, err
		}
	} else {
		next = s.resolveProviderID(ctx, next)
	}
	if next.AI.EmbeddingProviderID > 0 {
		if _, err := s.q.GetAIProvider(ctx, next.AI.EmbeddingProviderID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Settings{}, 0, fmt.Errorf("%w: file search provider not found", ErrInvalidProvider)
			}
			return Settings{}, 0, err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return Settings{}, 0, err
	}
	row, err := s.q.UpsertInstanceSettings(ctx, admindb.UpsertInstanceSettingsParams{
		Settings:  data,
		UpdatedBy: actorID,
	})
	if err != nil {
		return Settings{}, 0, err
	}
	s.settingsMu.Lock()
	s.settings = next
	s.settingsVersion = row.Version
	s.settingsLoaded = true
	s.settingsMu.Unlock()
	s.InvalidateAuthCache(ctx)

	s.runtimeMu.RLock()
	runtime := s.runtime
	s.runtimeMu.RUnlock()
	if runtime != nil {
		if err := runtime.Apply(ctx, actorID, previous, next); err != nil {
			slog.Error("unable to apply AI runtime settings", slog.String("error", err.Error()))
		}
	}
	if err := s.applySettingsSideEffects(ctx, actorID, previous, next); err != nil {
		slog.Error("admin settings side effects failed", slog.String("error", err.Error()))
	}
	if err := s.Audit(ctx, actorID, "settings.updated", "settings", "instance", map[string]any{
		"version": row.Version,
	}); err != nil {
		slog.Warn("unable to write settings audit log", slog.String("error", err.Error()))
	}
	return next, row.Version, nil
}

func (s *Service) applySettingsSideEffects(ctx context.Context, actorID int64, previous, next Settings) error {
	if previous.Storage.DefaultQuotaBytes != next.Storage.DefaultQuotaBytes {
		if _, err := s.q.UpdateStorageQuotaForAll(ctx, next.Storage.DefaultQuotaBytes); err != nil {
			return err
		}
	}
	if previous.AI.Ingest != next.AI.Ingest {
		raw, _ := json.Marshal(next.AI.Ingest)
		if _, err := s.q.UpdateDefaultIngestProfiles(ctx, raw); err != nil {
			return err
		}
		if next.AI.Enabled {
			if _, err := s.ReindexAll(ctx, actorID, "ingest_defaults_changed"); err != nil {
				slog.Warn("unable to reindex after ingest defaults changed", slog.String("error", err.Error()))
			}
		}
	}
	if !previous.AI.Enabled && next.AI.Enabled {
		if _, err := s.ReindexAll(ctx, actorID, "ai_enabled"); err != nil {
			slog.Warn("unable to reindex after AI enabled", slog.String("error", err.Error()))
		}
	}
	if previous.AI.DescriptionsDisabled != next.AI.DescriptionsDisabled {
		if _, err := s.ReindexAll(ctx, actorID, "descriptions_changed"); err != nil {
			slog.Warn("unable to reindex after descriptions setting changed", slog.String("error", err.Error()))
		}
	}
	return nil
}

func (s *Service) InjectRuntime(runtime *Runtime) {
	s.runtimeMu.Lock()
	s.runtime = runtime
	s.runtimeMu.Unlock()
}

func (s *Service) Runtime() *Runtime {
	s.runtimeMu.RLock()
	defer s.runtimeMu.RUnlock()
	return s.runtime
}

// Audit records an administrator mutation.
func (s *Service) Audit(ctx context.Context, actorID int64, action, targetType, targetID string, metadata map[string]any) error {
	if metadata == nil {
		metadata = map[string]any{}
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return s.q.InsertAuditLog(ctx, admindb.InsertAuditLogParams{
		ID:         s.node.Generate().Int64(),
		ActorID:    actorID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Metadata:   raw,
	})
}

func (s *Service) auditWith(ctx context.Context, q *admindb.Queries, actorID int64, action, targetType, targetID string, metadata map[string]any) error {
	if metadata == nil {
		metadata = map[string]any{}
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, admindb.InsertAuditLogParams{
		ID:         s.node.Generate().Int64(),
		ActorID:    actorID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Metadata:   raw,
	})
}

// Invitations

type InvitationView struct {
	ID          int64      `json:"id,string" swaggertype:"string"`
	Email       string     `json:"email"`
	SystemAdmin bool       `json:"system_admin"`
	CreatedBy   int64      `json:"created_by,string" swaggertype:"string"`
	CreatorName string     `json:"creator_name"`
	ExpiresAt   time.Time  `json:"expires_at" swaggertype:"string" format:"date-time"`
	AcceptedAt  *time.Time `json:"accepted_at,omitempty" swaggertype:"string" format:"date-time"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt   time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	Status      string     `json:"status" enums:"pending,accepted,revoked,expired"`
}

type InvitationDelivery struct {
	InvitationView
	InviteURL  string `json:"invite_url"`
	EmailSent  bool   `json:"email_sent"`
	EmailError string `json:"email_error,omitempty"`
}

type InvitationValidation struct {
	Valid       bool       `json:"valid"`
	Email       string     `json:"email,omitempty"`
	SystemAdmin bool       `json:"system_admin,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty" swaggertype:"string" format:"date-time"`
	Reason      string     `json:"reason,omitempty"`
}

// Members

type MemberView struct {
	ID            int64      `json:"id,string" swaggertype:"string"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	SystemAdmin   bool       `json:"system_admin"`
	Disabled      bool       `json:"disabled"`
	DisabledAt    *time.Time `json:"disabled_at,omitempty" swaggertype:"string" format:"date-time"`
	CreatedAt     time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	UsedBytes     int64      `json:"used_bytes"`
	ReservedBytes int64      `json:"reserved_bytes"`
	QuotaBytes    *int64     `json:"quota_bytes,omitempty"`
}

type MemberUpdateResult struct {
	Member      MemberView
	KratosID    string
	NowDisabled bool
	NowActive   bool
}

// Audit log

type AuditEntry struct {
	ID         int64           `json:"id,string" swaggertype:"string"`
	ActorID    *int64          `json:"actor_id,omitempty" swaggertype:"string"`
	ActorName  string          `json:"actor_name"`
	ActorEmail string          `json:"actor_email"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Metadata   json.RawMessage `json:"metadata"`
	CreatedAt  time.Time       `json:"created_at" swaggertype:"string" format:"date-time"`
}

type AuditPage struct {
	Items []AuditEntry `json:"items"`
	Total int64        `json:"total"`
}

// AI providers

type ProviderView struct {
	ID          int64     `json:"id,string" swaggertype:"string"`
	Kind        string    `json:"kind" enums:"ollama,openrouter,openai-compatible"`
	Name        string    `json:"name"`
	BaseURL     string    `json:"base_url"`
	Enabled     bool      `json:"enabled"`
	HasAPIKey   bool      `json:"has_api_key"`
	APIKeyLast4 string    `json:"api_key_last4,omitempty"`
	CreatedAt   time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt   time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ProviderInput struct {
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	BaseURL string  `json:"base_url"`
	APIKey  *string `json:"api_key,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

func (s *Service) encryptionKey() []byte {
	key := strings.TrimSpace(s.cfg.EncryptionKey)
	if key == "" {
		key = "folio-default-encryption-key"
	}
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

func (s *Service) encryptSecret(plain string) (string, error) {
	block, err := aes.NewCipher(s.encryptionKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (s *Service) decryptSecret(encoded string) (string, error) {
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.encryptionKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("encrypted secret is truncated")
	}
	nonce, payload := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
