package admin

import (
	"fmt"
	"net/mail"
	"strings"

	"github.com/FlameInTheDark/folio/internal/ingest"
)

const (
	DefaultMaxUploadBytes   = 500 * 1000 * 1000
	DefaultQuotaBytes       = 100 * 1000 * 1000 * 1000
	DefaultTrashDays        = 30
	DefaultSessionHours     = 720
	DefaultActivityDays     = 90
	DefaultNotificationDays = 90
	DefaultMinScore         = 0.55
	DefaultScoreRatio       = 0.94
	MaxSettingsJSONBytes    = 256 * 1024
	maxEmbeddingDimensions  = 8192
)

type Settings struct {
	Workspace    WorkspaceSettings    `json:"workspace"`
	Registration RegistrationSettings `json:"registration"`
	Storage      StorageSettings      `json:"storage"`
	AI           AISettings           `json:"ai"`
	Security     SecuritySettings     `json:"security"`
	WebDAV       WebDAVSettings       `json:"webdav"`
	Calendar     CalendarSettings     `json:"calendar"`
}

type WorkspaceSettings struct {
	Name         string `json:"name"`
	ContactEmail string `json:"contact_email"`
}

type RegistrationSettings struct {
	InviteOnly bool `json:"invite_only"`
}

type StorageSettings struct {
	DefaultQuotaBytes  int64 `json:"default_quota_bytes"`
	MaxUploadBytes     int64 `json:"max_upload_bytes"`
	TrashRetentionDays int   `json:"trash_retention_days"`
	Versioning         bool  `json:"versioning"`
}

type AISettings struct {
	Enabled                  bool                 `json:"enabled"`
	IndexNewUploadsByDefault bool                 `json:"index_new_uploads_by_default"`
	ReingestOnUpdate         bool                 `json:"reingest_on_update"`
	ProcessMedia             bool                 `json:"process_media"`
	DescriptionsDisabled     bool                 `json:"descriptions_disabled"`
	ProviderID               int64                `json:"provider_id,string"`
	EmbeddingProviderID      int64                `json:"embedding_provider_id,string"`
	ChatModel                string               `json:"chat_model"`
	EmbeddingModel           string               `json:"embedding_model"`
	EmbeddingDimensions      int                  `json:"embedding_dimensions"`
	Ingest                   ingest.ProfileConfig `json:"ingest"`
	RetrievalMinScore        float64              `json:"retrieval_min_score"`
	RetrievalScoreRatio      float64              `json:"retrieval_score_ratio"`
}

type SecuritySettings struct {
	RequireMFA                bool `json:"require_mfa"`
	SessionLifetimeHours      int  `json:"session_lifetime_hours"`
	ActivityRetentionDays     int  `json:"activity_retention_days"`
	NotificationRetentionDays int  `json:"notification_retention_days"`
}

type WebDAVSettings struct {
	Enabled bool `json:"enabled"`
}

type CalendarSettings struct {
	Enabled bool `json:"enabled"`
}

type Defaults struct {
	ChatModel           string
	EmbeddingModel      string
	EmbeddingDimensions int
	MinScore            float64
	ScoreRatio          float64
}

func DefaultSettings(d Defaults) Settings {
	chatModel := strings.TrimSpace(d.ChatModel)
	if chatModel == "" {
		chatModel = "gemma4:e4b"
	}
	embeddingModel := strings.TrimSpace(d.EmbeddingModel)
	if embeddingModel == "" {
		embeddingModel = "embeddinggemma-2:latest"
	}
	dims := d.EmbeddingDimensions
	if dims <= 0 {
		dims = 768
	}
	minScore := d.MinScore
	if minScore <= 0 {
		minScore = DefaultMinScore
	}
	scoreRatio := d.ScoreRatio
	if scoreRatio <= 0 || scoreRatio > 1 {
		scoreRatio = DefaultScoreRatio
	}
	return Settings{
		Workspace: WorkspaceSettings{
			Name:         "My workspace",
			ContactEmail: "admin@example.com",
		},
		Registration: RegistrationSettings{InviteOnly: false},
		Storage: StorageSettings{
			DefaultQuotaBytes:  DefaultQuotaBytes,
			MaxUploadBytes:     DefaultMaxUploadBytes,
			TrashRetentionDays: DefaultTrashDays,
			Versioning:         true,
		},
		AI: AISettings{
			Enabled:                  true,
			IndexNewUploadsByDefault: true,
			ReingestOnUpdate:         false,
			ProcessMedia:             true,
			ChatModel:                chatModel,
			EmbeddingModel:           embeddingModel,
			EmbeddingDimensions:      dims,
			Ingest:                   ingest.DefaultProfileConfig(),
			RetrievalMinScore:        minScore,
			RetrievalScoreRatio:      scoreRatio,
		},
		Security: SecuritySettings{
			RequireMFA:                false,
			SessionLifetimeHours:      DefaultSessionHours,
			ActivityRetentionDays:     DefaultActivityDays,
			NotificationRetentionDays: DefaultNotificationDays,
		},
		Calendar: CalendarSettings{Enabled: true},
	}
}

// Normalize fills missing fields on settings loaded from older stored JSON.
func (s Settings) Normalize(d Defaults) Settings {
	def := DefaultSettings(d)
	if strings.TrimSpace(s.Workspace.Name) == "" {
		s.Workspace.Name = def.Workspace.Name
	}
	if strings.TrimSpace(s.Workspace.ContactEmail) == "" {
		s.Workspace.ContactEmail = def.Workspace.ContactEmail
	}
	if s.Storage.DefaultQuotaBytes <= 0 {
		s.Storage.DefaultQuotaBytes = def.Storage.DefaultQuotaBytes
	}
	if s.Storage.MaxUploadBytes <= 0 {
		s.Storage.MaxUploadBytes = def.Storage.MaxUploadBytes
	}
	if s.Storage.TrashRetentionDays <= 0 {
		s.Storage.TrashRetentionDays = def.Storage.TrashRetentionDays
	}
	if strings.TrimSpace(s.AI.ChatModel) == "" {
		s.AI.ChatModel = def.AI.ChatModel
	}
	if strings.TrimSpace(s.AI.EmbeddingModel) == "" {
		s.AI.EmbeddingModel = def.AI.EmbeddingModel
	}
	if s.AI.EmbeddingDimensions <= 0 {
		s.AI.EmbeddingDimensions = def.AI.EmbeddingDimensions
	}
	if s.AI.Ingest.ChunkSize <= 0 {
		s.AI.Ingest = def.AI.Ingest
	}
	ing := &s.AI.Ingest
	if ing.ChunkOverlap < 0 || ing.ChunkOverlap >= ing.ChunkSize {
		ing.ChunkOverlap = 0
	}
	if ing.VideoFrames <= 0 {
		ing.VideoFrames = def.AI.Ingest.VideoFrames
	}
	if ing.VideoAudioSeconds <= 0 {
		ing.VideoAudioSeconds = def.AI.Ingest.VideoAudioSeconds
	}
	if ing.PDFPages <= 0 {
		ing.PDFPages = def.AI.Ingest.PDFPages
	}
	if ing.MaxMediaBytes <= 0 {
		ing.MaxMediaBytes = def.AI.Ingest.MaxMediaBytes
	}
	if ing.MaxTextBytes <= 0 {
		ing.MaxTextBytes = def.AI.Ingest.MaxTextBytes
	}
	if s.AI.RetrievalMinScore < 0 || s.AI.RetrievalMinScore > 1 {
		s.AI.RetrievalMinScore = def.AI.RetrievalMinScore
	}
	if s.AI.RetrievalScoreRatio <= 0 || s.AI.RetrievalScoreRatio > 1 {
		s.AI.RetrievalScoreRatio = def.AI.RetrievalScoreRatio
	}
	if s.Security.SessionLifetimeHours <= 0 || s.Security.SessionLifetimeHours > 720 {
		s.Security.SessionLifetimeHours = def.Security.SessionLifetimeHours
	}
	if s.Security.ActivityRetentionDays <= 0 {
		s.Security.ActivityRetentionDays = def.Security.ActivityRetentionDays
	}
	if s.Security.NotificationRetentionDays <= 0 {
		s.Security.NotificationRetentionDays = def.Security.NotificationRetentionDays
	}
	return s
}

func (s Settings) Validate() error {
	if name := strings.TrimSpace(s.Workspace.Name); name == "" || len([]rune(name)) > 80 {
		return fmt.Errorf("workspace name must be between 1 and 80 characters")
	}
	contact := strings.TrimSpace(s.Workspace.ContactEmail)
	if contact == "" {
		return fmt.Errorf("admin contact email is required")
	}
	if _, err := mail.ParseAddress(contact); err != nil {
		return fmt.Errorf("admin contact email is invalid")
	}
	if s.Storage.DefaultQuotaBytes < 1_000_000 || s.Storage.DefaultQuotaBytes > 1_000_000_000_000_000 {
		return fmt.Errorf("default storage quota must be between 1 MB and 1 PB")
	}
	if s.Storage.MaxUploadBytes < 1_000_000 || s.Storage.MaxUploadBytes > 100_000_000_000 {
		return fmt.Errorf("maximum upload size must be between 1 MB and 100 GB")
	}
	if s.Storage.TrashRetentionDays < 1 || s.Storage.TrashRetentionDays > 3650 {
		return fmt.Errorf("trash retention must be between 1 and 3650 days")
	}
	if s.AI.ProviderID < 0 {
		return fmt.Errorf("invalid AI provider")
	}
	if s.AI.EmbeddingProviderID < 0 {
		return fmt.Errorf("invalid file search AI provider")
	}
	if model := strings.TrimSpace(s.AI.ChatModel); model == "" || len(model) > 200 {
		return fmt.Errorf("chat model is required")
	}
	if model := strings.TrimSpace(s.AI.EmbeddingModel); model == "" || len(model) > 200 {
		return fmt.Errorf("embedding model is required")
	}
	if s.AI.EmbeddingDimensions < 1 || s.AI.EmbeddingDimensions > maxEmbeddingDimensions {
		return fmt.Errorf("embedding dimensions must be between 1 and %d", maxEmbeddingDimensions)
	}
	if err := validateIngest(s.AI.Ingest); err != nil {
		return err
	}
	if s.AI.RetrievalMinScore < 0 || s.AI.RetrievalMinScore > 1 {
		return fmt.Errorf("retrieval minimum score must be between 0 and 1")
	}
	if s.AI.RetrievalScoreRatio <= 0 || s.AI.RetrievalScoreRatio > 1 {
		return fmt.Errorf("retrieval score ratio must be between 0 and 1")
	}
	if s.Security.SessionLifetimeHours < 1 || s.Security.SessionLifetimeHours > 720 {
		return fmt.Errorf("session lifetime must be between 1 and 720 hours")
	}
	if s.Security.ActivityRetentionDays < 1 || s.Security.ActivityRetentionDays > 3650 {
		return fmt.Errorf("activity retention must be between 1 and 3650 days")
	}
	if s.Security.NotificationRetentionDays < 1 || s.Security.NotificationRetentionDays > 3650 {
		return fmt.Errorf("notification retention must be between 1 and 3650 days")
	}
	return nil
}

func validateIngest(c ingest.ProfileConfig) error {
	if c.ChunkSize < 50 || c.ChunkSize > 200_000 {
		return fmt.Errorf("chunk size must be between 50 and 200000 characters")
	}
	if c.ChunkOverlap < 0 || c.ChunkOverlap >= c.ChunkSize {
		return fmt.Errorf("chunk overlap must be at least 0 and smaller than chunk size")
	}
	if c.VideoFrames < 1 || c.VideoFrames > 100 {
		return fmt.Errorf("video frames must be between 1 and 100")
	}
	if c.VideoAudioSeconds < 1 || c.VideoAudioSeconds > 3600 {
		return fmt.Errorf("video audio duration must be between 1 and 3600 seconds")
	}
	if c.PDFPages < 1 || c.PDFPages > 1000 {
		return fmt.Errorf("PDF page limit must be between 1 and 1000")
	}
	if c.MaxMediaBytes < 1_000_000 || c.MaxMediaBytes > 10_000_000_000 {
		return fmt.Errorf("maximum media size must be between 1 MB and 10 GB")
	}
	if c.MaxTextBytes < 1024 || c.MaxTextBytes > 100_000_000 {
		return fmt.Errorf("maximum text size must be between 1 KB and 100 MB")
	}
	return nil
}

func (s Settings) NormalizeForSave() Settings {
	s.Workspace.Name = strings.TrimSpace(s.Workspace.Name)
	s.Workspace.ContactEmail = strings.TrimSpace(s.Workspace.ContactEmail)
	s.AI.ChatModel = strings.TrimSpace(s.AI.ChatModel)
	s.AI.EmbeddingModel = strings.TrimSpace(s.AI.EmbeddingModel)
	return s
}

// PublicInstance is the safe subset of settings available before login.
type PublicInstance struct {
	WorkspaceName            string `json:"workspace_name"`
	InviteOnly               bool   `json:"invite_only"`
	AIEnabled                bool   `json:"ai_enabled"`
	AIDescriptionsEnabled    bool   `json:"ai_descriptions_enabled"`
	IndexNewUploadsByDefault bool   `json:"index_new_uploads_by_default"`
	AIReingestOnUpdate       bool   `json:"ai_reingest_on_update"`
	MaxUploadBytes           int64  `json:"max_upload_bytes"`
	DefaultQuotaBytes        int64  `json:"default_quota_bytes"`
	TrashRetentionDays       int    `json:"trash_retention_days"`
	Versioning               bool   `json:"versioning"`
	RequireMFA               bool   `json:"require_mfa"`
	WebDAVEnabled            bool   `json:"webdav_enabled"`
	CalendarEnabled          bool   `json:"calendar_enabled"`
}

func (s Settings) Public() PublicInstance {
	return PublicInstance{
		WorkspaceName:            s.Workspace.Name,
		InviteOnly:               s.Registration.InviteOnly,
		AIEnabled:                s.AI.Enabled,
		AIDescriptionsEnabled:    !s.AI.DescriptionsDisabled,
		IndexNewUploadsByDefault: s.AI.IndexNewUploadsByDefault,
		AIReingestOnUpdate:       s.AI.ReingestOnUpdate,
		MaxUploadBytes:           s.Storage.MaxUploadBytes,
		DefaultQuotaBytes:        s.Storage.DefaultQuotaBytes,
		TrashRetentionDays:       s.Storage.TrashRetentionDays,
		Versioning:               s.Storage.Versioning,
		RequireMFA:               s.Security.RequireMFA,
		WebDAVEnabled:            s.WebDAV.Enabled,
		CalendarEnabled:          s.Calendar.Enabled,
	}
}
