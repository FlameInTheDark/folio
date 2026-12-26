package admin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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

func HashInvitationToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func newInvitationToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func invitationStatus(now time.Time, acceptedAt, revokedAt pgtype.Timestamptz, expiresAt pgtype.Timestamptz) string {
	switch {
	case revokedAt.Valid:
		return "revoked"
	case acceptedAt.Valid:
		return "accepted"
	case !expiresAt.Valid || !expiresAt.Time.After(now):
		return "expired"
	default:
		return "pending"
	}
}

func invitationViewFromRow(row admindb.Invitation, creatorName string, now time.Time) InvitationView {
	return InvitationView{
		ID:          row.ID,
		Email:       row.Email,
		SystemAdmin: row.SystemAdmin,
		CreatedBy:   row.CreatedBy,
		CreatorName: creatorName,
		ExpiresAt:   row.ExpiresAt.Time,
		AcceptedAt:  timePtr(row.AcceptedAt),
		RevokedAt:   timePtr(row.RevokedAt),
		CreatedAt:   row.CreatedAt.Time,
		Status:      invitationStatus(now, row.AcceptedAt, row.RevokedAt, row.ExpiresAt),
	}
}

func (s *Service) ListInvitations(ctx context.Context, limit, offset int) ([]InvitationView, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.q.ListInvitationViews(ctx, admindb.ListInvitationViewsParams{
		PageSize:   int32(limit),
		PageOffset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	items := make([]InvitationView, 0, len(rows))
	for _, row := range rows {
		rowInv := admindb.Invitation{
			ID: row.ID, Email: row.Email, TokenHash: row.TokenHash, SystemAdmin: row.SystemAdmin,
			CreatedBy: row.CreatedBy, ExpiresAt: row.ExpiresAt, AcceptedAt: row.AcceptedAt,
			AcceptedBy: row.AcceptedBy, RevokedAt: row.RevokedAt, CreatedAt: row.CreatedAt,
		}
		items = append(items, invitationViewFromRow(rowInv, row.CreatorName, now))
	}
	return items, nil
}

func (s *Service) CreateInvitation(ctx context.Context, actorID int64, rawEmail string, systemAdmin bool, expiryDays int) (InvitationDelivery, error) {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, "@") {
		return InvitationDelivery{}, fmt.Errorf("%w: invalid email address", ErrInvalidInput)
	}
	if expiryDays <= 0 {
		expiryDays = 7
	}
	if expiryDays > 90 {
		return InvitationDelivery{}, fmt.Errorf("%w: invitation expiry must be between 1 and 90 days", ErrInvalidInput)
	}
	if _, err := s.q.GetUserByEmail(ctx, email); err == nil {
		return InvitationDelivery{}, ErrEmailExists
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return InvitationDelivery{}, err
	}
	token, err := newInvitationToken()
	if err != nil {
		return InvitationDelivery{}, err
	}
	tokenHash := HashInvitationToken(token)
	expiresAt := time.Now().Add(time.Duration(expiryDays) * 24 * time.Hour)
	settings, _ := s.GetSettings(ctx)
	var row admindb.Invitation
	var creatorName string
	var inviteID int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		if err := q.RevokePendingInvitationByEmail(ctx, email); err != nil {
			return err
		}
		inviteID = s.node.Generate().Int64()
		created, err := q.CreateInvitation(ctx, admindb.CreateInvitationParams{
			ID:          inviteID,
			Email:       email,
			TokenHash:   tokenHash,
			SystemAdmin: systemAdmin,
			CreatedBy:   actorID,
			ExpiresAt:   pgtype.Timestamptz{Time: expiresAt, Valid: true},
		})
		if err != nil {
			return err
		}
		row = created
		creator, _ := q.GetMember(ctx, actorID)
		creatorName = creator.Name
		return s.auditWith(ctx, q, actorID, "invitation.created", "invitation", fmt.Sprintf("%d", inviteID), map[string]any{
			"email": email, "system_admin": systemAdmin, "expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
	})
	if err != nil {
		return InvitationDelivery{}, err
	}
	url := s.inviteURL(token)
	delivery := InvitationDelivery{
		InvitationView: invitationViewFromRow(row, creatorName, time.Now()),
		InviteURL:      url,
	}
	if s.mailer.Configured() {
		if err := s.mailer.SendInvitation(ctx, email, settings.Workspace.Name, url, expiresAt); err != nil {
			delivery.EmailError = err.Error()
			slog.Warn("unable to send invitation email", slog.String("email", email), slog.String("error", err.Error()))
		} else {
			delivery.EmailSent = true
		}
	}
	return delivery, nil
}

func (s *Service) ResendInvitation(ctx context.Context, actorID, id int64, expiryDays int) (InvitationDelivery, error) {
	if expiryDays <= 0 {
		expiryDays = 7
	}
	if expiryDays > 90 {
		return InvitationDelivery{}, fmt.Errorf("%w: invitation expiry must be between 1 and 90 days", ErrInvalidInput)
	}
	token, err := newInvitationToken()
	if err != nil {
		return InvitationDelivery{}, err
	}
	expiresAt := time.Now().Add(time.Duration(expiryDays) * 24 * time.Hour)
	settings, _ := s.GetSettings(ctx)
	var row admindb.Invitation
	var view InvitationView
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		updated, err := q.RotateInvitation(ctx, admindb.RotateInvitationParams{
			TokenHash: HashInvitationToken(token),
			ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
			ID:        id,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvitationGone
			}
			return err
		}
		row = updated
		iv, err := q.GetInvitationByID(ctx, id)
		if err != nil {
			return err
		}
		view = InvitationView{
			ID: updated.ID, Email: updated.Email, SystemAdmin: updated.SystemAdmin, CreatedBy: updated.CreatedBy,
			CreatorName: iv.CreatorName, ExpiresAt: updated.ExpiresAt.Time, CreatedAt: updated.CreatedAt.Time,
			Status: invitationStatus(time.Now(), updated.AcceptedAt, updated.RevokedAt, updated.ExpiresAt),
		}
		return s.auditWith(ctx, q, actorID, "invitation.resent", "invitation", fmt.Sprintf("%d", id), map[string]any{
			"email": updated.Email, "expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
	})
	if err != nil {
		return InvitationDelivery{}, err
	}
	url := s.inviteURL(token)
	delivery := InvitationDelivery{InvitationView: view, InviteURL: url}
	if s.mailer.Configured() {
		if err := s.mailer.SendInvitation(ctx, row.Email, settings.Workspace.Name, url, expiresAt); err != nil {
			delivery.EmailError = err.Error()
			slog.Warn("unable to resend invitation email", slog.String("email", row.Email), slog.String("error", err.Error()))
		} else {
			delivery.EmailSent = true
		}
	}
	return delivery, nil
}

func (s *Service) RevokeInvitation(ctx context.Context, actorID, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		row, err := q.GetInvitationByID(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		n, err := q.RevokeInvitation(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrInvitationGone
		}
		return s.auditWith(ctx, q, actorID, "invitation.revoked", "invitation", fmt.Sprintf("%d", id), map[string]any{
			"email": row.Email,
		})
	})
}

func (s *Service) inviteURL(token string) string {
	return fmt.Sprintf("%s/#/register?invite=%s", s.cfg.PublicURL, url.QueryEscape(token))
}

func (s *Service) ValidateInvitation(ctx context.Context, token string) InvitationValidation {
	token = strings.TrimSpace(token)
	if token == "" {
		return InvitationValidation{Valid: false, Reason: "invitation code is required"}
	}
	row, err := s.q.GetInvitationByTokenHash(ctx, HashInvitationToken(token))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InvitationValidation{Valid: false, Reason: "invitation was not found"}
		}
		slog.Warn("unable to validate invitation", slog.String("error", err.Error()))
		return InvitationValidation{Valid: false, Reason: "unable to validate invitation"}
	}
	status := invitationStatus(time.Now(), row.AcceptedAt, row.RevokedAt, row.ExpiresAt)
	if status != "pending" {
		reason := "invitation is " + status
		return InvitationValidation{Valid: false, Reason: reason}
	}
	expires := row.ExpiresAt.Time
	return InvitationValidation{
		Valid:       true,
		Email:       row.Email,
		SystemAdmin: row.SystemAdmin,
		ExpiresAt:   &expires,
	}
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

func memberView(id int64, name, email string, systemAdmin bool, disabledAt pgtype.Timestamptz, createdAt pgtype.Timestamptz, used, reserved int64, quota *int64) MemberView {
	return MemberView{
		ID: id, Name: name, Email: email, SystemAdmin: systemAdmin, Disabled: disabledAt.Valid,
		DisabledAt: timePtr(disabledAt), CreatedAt: createdAt.Time, UsedBytes: used,
		ReservedBytes: reserved, QuotaBytes: quota,
	}
}

func (s *Service) ListMembers(ctx context.Context) ([]MemberView, error) {
	rows, err := s.q.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]MemberView, 0, len(rows))
	for _, row := range rows {
		items = append(items, memberView(row.ID, row.Name, row.Email, row.SystemAdmin, row.DisabledAt, row.CreatedAt, row.UsedBytes, row.ReservedBytes, row.QuotaBytes))
	}
	return items, nil
}

func (s *Service) GetMember(ctx context.Context, id int64) (MemberView, error) {
	row, err := s.q.GetMember(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MemberView{}, ErrNotFound
		}
		return MemberView{}, err
	}
	return memberView(row.ID, row.Name, row.Email, row.SystemAdmin, row.DisabledAt, row.CreatedAt, row.UsedBytes, row.ReservedBytes, row.QuotaBytes), nil
}

type MemberUpdateResult struct {
	Member      MemberView
	KratosID    string
	NowDisabled bool
	NowActive   bool
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", u.Bytes[0:4], u.Bytes[4:6], u.Bytes[6:8], u.Bytes[8:10], u.Bytes[10:16])
}

func (s *Service) UpdateMember(ctx context.Context, actorID, targetID int64, systemAdmin, disabled *bool) (MemberUpdateResult, error) {
	var result MemberUpdateResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		if err := q.LockAdminMembers(ctx); err != nil {
			return err
		}
		target, err := q.GetMember(ctx, targetID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		nextAdmin := target.SystemAdmin
		if systemAdmin != nil {
			nextAdmin = *systemAdmin
		}
		nextDisabled := target.DisabledAt.Valid
		if disabled != nil {
			nextDisabled = *disabled
		}
		wasActiveAdmin := target.SystemAdmin && !target.DisabledAt.Valid
		willActiveAdmin := nextAdmin && !nextDisabled
		if wasActiveAdmin && !willActiveAdmin {
			count, err := q.CountActiveSystemAdmins(ctx)
			if err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastAdmin
			}
		}
		var updated admindb.User
		if systemAdmin != nil && nextAdmin != target.SystemAdmin {
			updated, err = q.SetUserSystemAdmin(ctx, admindb.SetUserSystemAdminParams{SystemAdmin: nextAdmin, ID: targetID})
			if err != nil {
				return err
			}
		} else {
			updated, err = q.SetUserSystemAdmin(ctx, admindb.SetUserSystemAdminParams{SystemAdmin: target.SystemAdmin, ID: targetID})
			if err != nil {
				return err
			}
		}
		if disabled != nil && nextDisabled != target.DisabledAt.Valid {
			updated, err = q.SetUserDisabledAt(ctx, admindb.SetUserDisabledAtParams{Disabled: nextDisabled, ID: targetID})
			if err != nil {
				return err
			}
		}
		member, err := q.GetMember(ctx, targetID)
		if err != nil {
			return err
		}
		result.Member = memberView(member.ID, member.Name, member.Email, member.SystemAdmin, member.DisabledAt, member.CreatedAt, member.UsedBytes, member.ReservedBytes, member.QuotaBytes)
		result.KratosID = uuidString(updated.KratosID)
		result.NowDisabled = nextDisabled && !target.DisabledAt.Valid
		result.NowActive = !nextDisabled && target.DisabledAt.Valid
		metadata := map[string]any{}
		if systemAdmin != nil && nextAdmin != target.SystemAdmin {
			metadata["system_admin"] = nextAdmin
		}
		if disabled != nil && nextDisabled != target.DisabledAt.Valid {
			metadata["disabled"] = nextDisabled
		}
		return s.auditWith(ctx, q, actorID, "member.updated", "member", fmt.Sprintf("%d", targetID), metadata)
	})
	if err == nil {
		s.InvalidateAuthCache(ctx)
	}
	return result, err
}

func (s *Service) GetMemberKratosID(ctx context.Context, id int64) (string, error) {
	row, err := s.q.GetMember(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	kratosID, err := s.q.GetUserByEmail(ctx, row.Email)
	if err != nil {
		return "", err
	}
	return uuidString(kratosID.KratosID), nil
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

func (s *Service) ListAudit(ctx context.Context, limit, offset int) (AuditPage, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	total, err := s.q.CountAuditLog(ctx)
	if err != nil {
		return AuditPage{}, err
	}
	rows, err := s.q.ListAuditLog(ctx, admindb.ListAuditLogParams{PageSize: int32(limit), PageOffset: int32(offset)})
	if err != nil {
		return AuditPage{}, err
	}
	items := make([]AuditEntry, 0, len(rows))
	for _, row := range rows {
		metadata := row.Metadata
		if len(metadata) == 0 {
			metadata = json.RawMessage(`{}`)
		}
		items = append(items, AuditEntry{
			ID: row.ID, ActorID: row.ActorID, ActorName: row.ActorName, ActorEmail: row.ActorEmail,
			Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID,
			Metadata: metadata, CreatedAt: row.CreatedAt.Time,
		})
	}
	return AuditPage{Items: items, Total: total}, nil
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

type ProviderInput struct {
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	BaseURL string  `json:"base_url"`
	APIKey  *string `json:"api_key,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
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

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
